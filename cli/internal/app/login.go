package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/remote"
	"pavilion/cli/internal/store"
	"pavilion/cli/internal/term"
)

func (a *App) login(ctx context.Context, args []string) error {
	fs := newFlags("login")
	caFile := fs.String("ca-file", "", "PEM file with an additional trusted certificate authority")
	insecure := fs.Bool("insecure-http", false, "allow plain http to a server on this machine")
	name := fs.String("device-name", "", "name shown in the web application (default: host name)")
	tokenStdin := fs.Bool("token-stdin", false, "read the API token from the first line of standard input")
	passwordStdin := fs.Bool("password-stdin", false, "read the password from the next line of standard input")
	args, err := a.parse(fs, "[https://server]", 0, 1, args)
	if err != nil {
		return err
	}
	dir, err := a.openStore()
	if err != nil {
		return err
	}
	lock, err := dir.Lock("login.lock")
	if err != nil {
		return err
	}
	defer lock.Close()

	c, err := dir.LoadCredentials()
	if errors.Is(err, store.ErrNotLoggedIn) {
		if len(args) == 0 {
			return usagef("the server URL is missing")
		}
		c, err = a.newLogin(ctx, args[0], *caFile, *insecure, *name, *tokenStdin)
		if err == nil {
			err = dir.SaveCredentials(c)
		}
	} else if err == nil && len(args) == 1 {
		server, parseErr := api.ParseServer(args[0], *insecure)
		if parseErr != nil {
			return &usageError{parseErr.Error()}
		}
		if server != c.Server {
			return fmt.Errorf("there is already a login for %s; run pavilion logout first", c.Server)
		}
	}
	if err != nil {
		return err
	}
	client, err := a.client(c)
	if err != nil {
		return err
	}
	return a.finishLogin(ctx, dir, c, client, *passwordStdin)
}

func (a *App) newLogin(ctx context.Context, rawURL, caFile string, insecure bool, name string, tokenStdin bool) (*store.Credentials, error) {
	server, err := api.ParseServer(rawURL, insecure)
	if err != nil {
		return nil, &usageError{err.Error()}
	}
	c := &store.Credentials{Server: server, DeviceID: crypto.NewID(), DeviceName: deviceName(name)}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		c.CAPEM = string(pem)
	}
	raw, err := a.readSecret(ctx, "API token", "PAVILION_TOKEN", "--token-stdin", tokenStdin)
	if err != nil {
		return nil, err
	}
	token, err := api.ParseToken(raw)
	if err != nil {
		return nil, err
	}
	c.Token = string(token)
	key, err := crypto.NewPrivateKey()
	if err != nil {
		return nil, err
	}
	if c.DevicePrivateKey, err = key.Marshal(); err != nil {
		return nil, err
	}
	client, err := a.client(c)
	if err != nil {
		return nil, err
	}
	me, err := client.Me(ctx)
	if err != nil {
		return nil, err
	}
	if me.Device != nil {
		return nil, errors.New("this API token is already bound to a device; create a new token for this computer")
	}
	if _, err := crypto.ParsePublicKey(me.AccountPublicKey); err != nil {
		return nil, fmt.Errorf("the account key sent by the server: %w", err)
	}
	c.UserID, c.Username, c.AccountPublicKey = me.User.ID, me.User.Username, me.AccountPublicKey
	return c, nil
}

func (a *App) readSecret(ctx context.Context, what, variable, flag string, fromStdin bool) (string, error) {
	secret := a.Getenv(variable)
	var err error
	switch {
	case fromStdin:
		secret, err = a.input.ReadLine(ctx)
	case secret != "":
	case a.input.Interactive():
		secret, err = a.input.ReadHidden(ctx, a.Stderr, what+" (input is hidden): ")
	default:
		return "", usagef("no %s: use a terminal, %s or the %s variable", what, flag, variable)
	}
	if err != nil {
		return "", fmt.Errorf("reading the %s: %w", what, err)
	}
	return secret, nil
}

func deviceName(name string) string {
	if name == "" {
		name, _ = os.Hostname()
	}
	name = strings.TrimSpace(strings.ToValidUTF8(name, ""))
	if name == "" {
		name = "CLI"
	}
	if utf8.RuneCountInString(name) > 64 {
		name = string([]rune(name)[:64])
	}
	return name
}

// finishLogin continues from whatever step an earlier attempt reached.
func (a *App) finishLogin(ctx context.Context, dir *store.Dir, c *store.Credentials, client *api.Client, passwordStdin bool) error {
	me, err := client.Me(ctx)
	if err != nil {
		return err
	}
	if err := remote.CheckIdentity(c, me); err != nil {
		return err
	}
	done := "Already logged in to %s as %s."
	if me.Device == nil {
		password, err := a.readSecret(ctx, "password", "PAVILION_PASSWORD", "--password-stdin", passwordStdin)
		if err != nil {
			return err
		}
		if err := remote.Enrol(ctx, client, dir, c, me.KDF, password); err != nil {
			return err
		}
		if me, err = client.Me(ctx); err != nil {
			return err
		}
		done = "Logged in to %s as %s."
	}
	if _, err := remote.Unlock(client, dir, c, me); err != nil {
		return err
	}
	a.printf(done, c.Server, term.Clean(c.Username))
	return nil
}

func (a *App) logout(_ context.Context, args []string) error {
	if _, err := a.parse(newFlags("logout"), "", 0, 0, args); err != nil {
		return err
	}
	dir, err := a.openStore()
	if err != nil {
		return err
	}
	lock, err := dir.Lock("login.lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	c, loadErr := dir.LoadCredentials()
	if errors.Is(loadErr, store.ErrNotLoggedIn) {
		return loadErr
	}
	if err := dir.Forget(); err != nil {
		return err
	}
	server := "the server"
	if loadErr == nil {
		server = c.Server
	}
	a.printf("The credentials for %s were deleted from this computer.", server)
	a.printf("Remove the device and its API token in the web application to revoke access.")
	return nil
}
