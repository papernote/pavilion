// Package logging writes structured logs to stderr and a file.
package logging

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// fanout keeps logging to the remaining writers when one fails, for example on a full disk.
type fanout []io.Writer

func (f fanout) Write(p []byte) (int, error) {
	for _, w := range f {
		w.Write(p)
	}
	return len(p), nil
}

// New logs to stderr and an append-only file at path; close the returned file on exit.
func New(path string, stderr io.Writer) (*slog.Logger, io.Closer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, err
	}
	f, err := openRotating(path, maxLogSize, keptLogs, stderr)
	if err != nil {
		return nil, nil, err
	}
	return slog.New(slog.NewTextHandler(fanout{stderr, f}, nil)), f, nil
}
