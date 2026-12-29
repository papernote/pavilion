package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"pavilion/server/internal/config"
)

// ErrLocked means another server process uses the same files.
var ErrLocked = errors.New("in use by another Pavilion server; stop it first")

// Lock keeps other servers away from the database, objects and uploads until release or the end of the process.
func Lock(cfg *config.Config) (release func(), err error) {
	return lock(databaseLock(cfg), filepath.Join(cfg.StoragePath, ".pavilion-lock"), filepath.Join(cfg.UploadsPath, ".pavilion-lock"))
}

// LockDatabase is Lock for commands that only replace the database.
func LockDatabase(cfg *config.Config) (release func(), err error) { return lock(databaseLock(cfg)) }

func databaseLock(cfg *config.Config) string { return cfg.DatabasePath + ".lock" }

// lock leaves the files behind on release, because deleting them would let two processes lock different files.
func lock(paths ...string) (release func(), err error) {
	var held []*os.File
	release = func() {
		for _, f := range held {
			f.Close()
		}
	}
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			release()
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			release()
			return nil, err
		}
		held = append(held, f)
		if err := lockFile(f); err != nil {
			release()
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return release, nil
}
