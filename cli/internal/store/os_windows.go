package store

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// checkPrivate trusts the ACL inherited from the user profile, because Go reports no useful mode bits here.
func checkPrivate(string, os.FileInfo) error { return nil }

func syncDir(string) error { return nil }

// LockFile takes an exclusive lock without waiting.
func LockFile(f *os.File) error {
	// The locked byte lies beyond any real content, so reads and writes stay possible.
	at := &windows.Overlapped{OffsetHigh: 1 << 30}
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, at)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrLocked
	}
	return err
}
