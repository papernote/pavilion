// Package app implements the pavilion commands.
package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/localfs"
	"pavilion/cli/internal/remote"
	"pavilion/cli/internal/store"
	"pavilion/cli/internal/syncer"
	"pavilion/cli/internal/term"
)

// Exit codes are a stable interface for scripts.
const (
	ExitOK = iota
	ExitFailure
	ExitUsage
	ExitAccess
	ExitNotFound
	ExitConflict
	ExitNetwork
	ExitIntegrity
	ExitQuota

	ExitInterrupted = 130
)

const usage = `Usage: pavilion <command> [flags] [arguments]

Commands:
  login     connect this computer to a server, or finish an earlier login
  logout    delete the stored credentials
  status    show the account, device and storage state
  ls        list a remote folder
  upload    upload files or folders
  download  download files or folders
  mkdir     create a remote folder
  rename    rename or move a remote item
  rm        move remote items to the trash
  sync      synchronize a local folder with a remote folder
  version   print the version

Remote paths start with / or are written as id:<ID>.
Run "pavilion <command> -h" for the flags of a command.
`

// App carries everything a command needs from its environment.
type App struct {
	Version string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
	// Sleep, Now and Settle are replaced in tests.
	Sleep  func(context.Context, time.Duration) error
	Now    func() time.Time
	Settle time.Duration
	// FoldCase treats names that differ only in case as equal local names.
	FoldCase bool

	input *term.Input
}

type usageError struct{ message string }

func (e *usageError) Error() string { return e.message }

func usagef(format string, args ...any) error { return &usageError{fmt.Sprintf(format, args...)} }

// partialError means that some items failed and were already reported.
type partialError struct {
	failed int
	quota  bool
}

func (e *partialError) Error() string { return fmt.Sprintf("%d item(s) failed", e.failed) }

// Run executes one command and returns the process exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	a.input = term.NewInput(a.Stdin)
	if a.Sleep == nil {
		a.Sleep = api.Sleep
	}
	if a.Now == nil {
		a.Now = time.Now
	}
	err := a.dispatch(ctx, args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}
	if ctx.Err() != nil {
		fmt.Fprintln(a.Stderr, "pavilion: interrupted")
		return ExitInterrupted
	}
	fmt.Fprintln(a.Stderr, "pavilion:", term.Clean(strings.ReplaceAll(err.Error(), "\n", "; ")))
	if hint := hintFor(err); hint != "" {
		fmt.Fprintln(a.Stderr, hint)
	}
	return exitCode(err)
}

func (a *App) dispatch(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Fprint(a.Stderr, usage)
		return usagef("no command given")
	}
	commands := map[string]func(context.Context, []string) error{
		"login": a.login, "logout": a.logout, "status": a.status, "ls": a.ls, "upload": a.upload,
		"download": a.download, "mkdir": a.mkdir, "rename": a.rename, "rm": a.rm, "sync": a.sync,
	}
	if run, ok := commands[args[0]]; ok {
		return run(ctx, args[1:])
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintln(a.Stdout, "pavilion", a.Version)
		return nil
	case "help", "-h", "-help", "--help":
		fmt.Fprint(a.Stdout, usage)
		return nil
	}
	fmt.Fprint(a.Stderr, usage)
	return usagef("unknown command %q", args[0])
}

func exitCode(err error) int {
	if e, ok := errors.AsType[*partialError](err); ok && e.quota {
		return ExitQuota
	}
	if _, ok := errors.AsType[*usageError](err); ok {
		return ExitUsage
	}
	if _, ok := errors.AsType[*syncer.GuardError](err); ok {
		return ExitConflict
	}
	_, notFound := errors.AsType[*remote.NotFoundError](err)
	_, ambiguous := errors.AsType[*remote.AmbiguousError](err)
	if notFound || ambiguous {
		return ExitNotFound
	}
	for _, target := range []error{remote.ErrKeyChanged, remote.ErrVaultChanged, crypto.ErrDecrypt, crypto.ErrMalformed,
		crypto.ErrRootMismatch, crypto.ErrManifestMismatch, crypto.ErrMissingChunk, crypto.ErrUnsupportedVersion, crypto.ErrUnsupportedAlgorithm} {
		if errors.Is(err, target) {
			return ExitIntegrity
		}
	}
	if errors.Is(err, store.ErrNotLoggedIn) || errors.Is(err, remote.ErrUnfinished) {
		return ExitAccess
	}
	if errors.Is(err, localfs.ErrExists) || errors.Is(err, localfs.ErrReplaced) || errors.Is(err, remote.ErrRemoteChanged) || errors.Is(err, errExists) {
		return ExitConflict
	}
	if e, ok := errors.AsType[*api.Error](err); ok {
		switch {
		case e.Code == "quota_exceeded" || e.Code == "too_large" || e.Code == "server_full":
			return ExitQuota
		case e.Status == 401 || e.Status == 403:
			return ExitAccess
		case e.Status == 404 || e.Status == 410:
			return ExitNotFound
		case e.Status == 409:
			return ExitConflict
		case e.Status == 429 || e.Status >= 500:
			return ExitNetwork
		}
	}
	if _, ok := errors.AsType[*api.NetworkError](err); ok {
		return ExitNetwork
	}
	return ExitFailure
}

const quotaHint = "A storage, item or file size limit is reached. Old versions and deleted files in the trash also use quota. Empty the trash after checking it, or ask an administrator for more space."

func hintFor(err error) string {
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "The server certificate is not trusted. For a private CA use pavilion login --ca-file."
	}
	if e, ok := errors.AsType[*partialError](err); ok && e.quota {
		return quotaHint
	}
	e, ok := errors.AsType[*api.Error](err)
	if !ok {
		return ""
	}
	switch e.Code {
	case "external_api_disabled":
		return "An administrator must enable the external API in the web application."
	case "insufficient_scope":
		return "Create an API token with the missing scope in the web application, then run pavilion logout and pavilion login."
	case "device_required":
		return "Run pavilion login to finish the login of this device."
	case "unauthorized":
		return "The API token is invalid, expired or revoked. Create a new one, then run pavilion logout and pavilion login."
	case "quota_exceeded":
		return quotaHint
	case "gone":
		return "The item was removed on the server in the meantime. List the folder again."
	case "too_large":
		return "The file is larger than the server allows."
	case "server_full":
		return "The disk of the server is full. Delete files and empty the trash, or ask the administrator to free space."
	case "rate_limited":
		return fmt.Sprintf("The server asks to wait %s before trying again.", e.RetryAfter)
	}
	return ""
}

// parse allows flags and operands in any order; everything after -- is an operand.
func (a *App) parse(fs *flag.FlagSet, operands string, minArgs, maxArgs int, args []string) ([]string, error) {
	fs.SetOutput(a.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(a.Stderr, "Usage: pavilion %s [flags] %s\n", fs.Name(), operands)
		fs.PrintDefaults()
	}
	var literal, out []string
	for i, arg := range args {
		if arg == "--" {
			args, literal = args[:i], args[i+1:]
			break
		}
	}
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, &usageError{err.Error()}
		}
		if args = fs.Args(); len(args) == 0 {
			break
		}
		out = append(out, args[0])
		args = args[1:]
	}
	out = append(out, literal...)
	if len(out) < minArgs || (maxArgs >= 0 && len(out) > maxArgs) {
		fs.Usage()
		return nil, usagef("wrong number of arguments")
	}
	return out, nil
}

func newFlags(name string) *flag.FlagSet { return flag.NewFlagSet(name, flag.ContinueOnError) }

func (a *App) openStore() (*store.Dir, error) {
	path := a.Getenv("PAVILION_CONFIG_DIR")
	if path == "" {
		var err error
		if path, err = store.DefaultPath(); err != nil {
			return nil, err
		}
	}
	return store.Open(path)
}

func (a *App) client(c *store.Credentials) (*api.Client, error) {
	// The opt-in for plain http was checked at login; the loopback rule always applies.
	server, err := api.ParseServer(c.Server, true)
	if err != nil {
		return nil, err
	}
	return api.New(api.Options{
		Server: server, Token: api.Token(c.Token), CAPEM: []byte(c.CAPEM), Agent: "pavilion-cli/" + a.Version,
		Sleep: a.Sleep, Notify: a.warn,
	})
}

// session unlocks the vault and checks the token's scopes before any work starts.
func (a *App) session(ctx context.Context, scopes ...string) (*remote.Session, error) {
	dir, err := a.openStore()
	if err != nil {
		return nil, err
	}
	c, err := dir.LoadCredentials()
	if err != nil {
		return nil, err
	}
	client, err := a.client(c)
	if err != nil {
		return nil, err
	}
	s, err := remote.Open(ctx, client, dir, c)
	if err != nil {
		return nil, err
	}
	s.Settle, s.Sleep = a.Settle, a.Sleep
	for _, scope := range scopes {
		if !s.Me.HasScope(scope) {
			return nil, &api.Error{Status: 403, Code: "insufficient_scope", Message: "the API token lacks the scope " + scope}
		}
	}
	return s, nil
}

func (a *App) printf(format string, args ...any) { fmt.Fprintf(a.Stdout, format+"\n", args...) }

func (a *App) warn(message string) { fmt.Fprintln(a.Stderr, term.Clean(message)) }

func (a *App) writeJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(a.Stdout, "%s\n", term.CleanJSON(b))
	return err
}

// confirm accepts only the full word yes.
func (a *App) confirm(ctx context.Context, question string) (bool, error) {
	fmt.Fprint(a.Stderr, question+" Type yes to continue: ")
	answer, err := a.input.ReadLine(ctx)
	if errors.Is(err, io.EOF) {
		fmt.Fprintln(a.Stderr)
		return false, errors.New("no answer could be read from standard input")
	}
	return strings.EqualFold(strings.TrimSpace(answer), "yes"), err
}

func formatSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	value, unit := float64(n), -1
	for value >= 1024 && unit < 4 {
		value /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %ciB", value, "KMGTP"[unit])
}
