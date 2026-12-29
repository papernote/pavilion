// Command pavilion is the official Pavilion command line client.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pavilion/cli/internal/app"
	"pavilion/cli/internal/localfs"
)

// version is set with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	a := &app.App{
		Version: version, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv, Settle: time.Second,
		FoldCase: localfs.CaseInsensitive(),
	}
	code := a.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
