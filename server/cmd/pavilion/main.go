// Command pavilion-server runs the Pavilion server and its maintenance commands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"pavilion/server/internal/certs"
	"pavilion/server/internal/config"
	"pavilion/server/internal/database"
	"pavilion/server/internal/instance"
	"pavilion/server/internal/storage"
)

// version is set with -ldflags "-X main.version=...".
var version = "dev"

const usage = `Usage: pavilion-server [command] [flags]

Commands:
  serve     run the server (default)
  cert      create a self-signed certificate for testing
  backup    back up the database
  restore   replace the database with a backup
  check     compare the database with the stored files
  pair      join a database and a storage_path that do not belong together
  health    check that the running server answers
  version   print the version

Run a command with -h to see its flags.
`

type command struct {
	environ []string
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c := command{os.Environ(), os.Stdin, os.Stdout, os.Stderr}
	err := c.run(ctx, os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pavilion-server:", err)
		stop()
		os.Exit(1)
	}
}

func (c command) run(ctx context.Context, args []string) error {
	name := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	switch name {
	case "serve":
		return c.serve(ctx, args)
	case "cert":
		return c.cert(args)
	case "backup":
		return c.backup(ctx, args)
	case "restore":
		return c.restore(ctx, args)
	case "check":
		return c.check(ctx, args)
	case "pair":
		return c.pair(ctx, args)
	case "health":
		return c.health(ctx, args)
	case "version":
		fmt.Fprintf(c.stdout, "pavilion-server %s (%s)\n", version, runtime.Version())
		return nil
	case "help":
		fmt.Fprint(c.stdout, usage)
		return nil
	}
	fmt.Fprint(c.stderr, usage)
	return fmt.Errorf("unknown command %q", name)
}

func (c command) flags(name, operands string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	fs.Usage = func() {
		if name == "serve" {
			fmt.Fprint(c.stderr, usage, "\n")
		}
		fmt.Fprintf(c.stderr, "Usage: pavilion-server %s [flags]%s\n", name, operands)
		fs.PrintDefaults()
	}
	return fs, fs.String("config", "", "path to a JSON configuration file")
}

func (c command) load(fs *flag.FlagSet, file *string, args []string, operands int) (*config.Config, error) {
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != operands {
		fs.Usage()
		return nil, fmt.Errorf("expected %d arguments, got %d", operands, fs.NArg())
	}
	return config.Load(*file, c.environ)
}

func (c command) cert(args []string) error {
	fs, file := c.flags("cert", "")
	certFile := fs.String("cert", "", "certificate file to create (default tls_cert or ./data/tls/cert.pem)")
	keyFile := fs.String("key", "", "private key file to create (default tls_key or ./data/tls/key.pem)")
	hosts := fs.String("host", "", "extra comma-separated host names and addresses")
	days := fs.Int("days", 365, "validity in days")
	cfg, err := c.load(fs, file, args, 0)
	if err != nil {
		return err
	}
	if *days < 1 {
		return errors.New("days must be positive")
	}
	certPath := firstNonEmpty(*certFile, cfg.TLSCert, "./data/tls/cert.pem")
	keyPath := firstNonEmpty(*keyFile, cfg.TLSKey, "./data/tls/key.pem")
	names := []string{"localhost", "127.0.0.1", "::1"}
	if h := cfg.Origin().Hostname(); h != "localhost" {
		names = append(names, h)
	}
	for h := range strings.SplitSeq(*hosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			names = append(names, h)
		}
	}
	if err := certs.GenerateSelfSigned(certPath, keyPath, names, time.Duration(*days)*24*time.Hour); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "certificate: %s\nprivate key: %s\n", certPath, keyPath)
	return nil
}

func (c command) backup(ctx context.Context, args []string) error {
	fs, file := c.flags("backup", "")
	cfg, err := c.load(fs, file, args, 0)
	if err != nil {
		return err
	}
	b, err := database.BackupFile(ctx, cfg.DatabasePath, cfg.BackupPath, database.KindManual)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, filepath.Join(cfg.BackupPath, b.Name))
	return nil
}

func (c command) restore(ctx context.Context, args []string) error {
	fs, file := c.flags("restore", " <backup file>")
	cfg, err := c.load(fs, file, args, 1)
	if err != nil {
		return err
	}
	release, err := instance.LockDatabase(cfg)
	if err != nil {
		return err
	}
	defer release()
	kept, err := database.Restore(ctx, cfg.DatabasePath, fs.Arg(0))
	if kept != "" {
		fmt.Fprintln(c.stdout, "previous database kept at", kept)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "restored", cfg.DatabasePath)
	if err := instance.Verify(ctx, cfg.DatabasePath, storage.View(cfg.StoragePath, cfg.UploadsPath)); err != nil {
		fmt.Fprintln(c.stderr, "warning: the server will not start yet:", err)
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
