package logging

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"time"
)

const (
	maxLogSize  = 10 << 20
	keptLogs    = 5
	retryRotate = time.Minute
)

// Append-only log file rotated to path.1, path.2 and so on when full.
type rotating struct {
	mu   sync.Mutex
	path string
	max  int64
	keep int
	f    *os.File
	size int64

	report  *slog.Logger
	retryAt time.Time // zero while rotation works
	dropped int
}

func openRotating(path string, max int64, keep int, stderr io.Writer) (*rotating, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return &rotating{path: path, max: max, keep: keep, f: f, size: info.Size(), report: slog.New(slog.NewTextHandler(stderr, nil))}, nil
}

// Write drops lines once a file that cannot be rotated has reached twice its normal size.
func (r *rotating) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.size > 0 && r.size+int64(len(p)) > r.max && !time.Now().Before(r.retryAt) {
		r.tryRotate()
	}
	if r.size > 0 && r.size+int64(len(p)) > 2*r.max {
		r.dropped++
		return len(p), nil
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// tryRotate reports only the first failure and the recovery, because it runs again and again.
func (r *rotating) tryRotate() {
	err := r.rotate()
	if err == nil {
		if !r.retryAt.IsZero() {
			r.report.Info("the log file is rotated again", "path", r.path, "dropped_lines", r.dropped)
		}
		r.retryAt, r.dropped = time.Time{}, 0
		return
	}
	if r.retryAt.IsZero() {
		r.report.Error("the log file cannot be rotated and stops growing soon", "path", r.path, "max_bytes", 2*r.max, "error", err)
	}
	r.retryAt = time.Now().Add(retryRotate)
}

func (r *rotating) name(i int) string {
	if i == 0 {
		return r.path
	}
	return fmt.Sprintf("%s.%d", r.path, i)
}

func (r *rotating) rotate() error {
	// Opened before any rename, so that a failure here cannot push old logs out.
	next := r.path + ".new"
	f, err := os.OpenFile(next, os.O_CREATE|os.O_TRUNC|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// Moving only up to the first gap keeps repeated failures from pushing old logs out.
	last := 1
	for last < r.keep {
		if _, err := os.Lstat(r.name(last)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		last++
	}
	for i := last; i > 0; i-- {
		if err := os.Rename(r.name(i-1), r.name(i)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errors.Join(err, f.Close())
		}
	}
	if err := os.Rename(next, r.path); err != nil {
		return errors.Join(err, os.Rename(r.name(1), r.path), f.Close())
	}
	old := r.f
	r.f, r.size = f, 0
	// The rotation is complete, so a failed close must not count as a failed rotation.
	old.Close()
	return nil
}

func (r *rotating) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.f.Close()
}
