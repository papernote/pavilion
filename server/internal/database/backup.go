package database

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"pavilion/server/internal/fsutil"
	"pavilion/server/migrations"
)

// Kind tells why a backup was made, so that pruning never removes other kinds.
type Kind string

const (
	KindManual       Kind = "manual"
	KindScheduled    Kind = "scheduled"
	KindPreMigration Kind = "pre-migration"
)

type Backup struct {
	Name      string
	Kind      Kind
	Size      int64
	CreatedAt time.Time
}

// ErrInUse means a running server still has the database open.
var ErrInUse = errors.New("database is in use; stop the server first")

const staleTempAge = 24 * time.Hour

const backupTime = "20060102T150405.000Z"

var backupName = regexp.MustCompile(`^pavilion-(\d{8}T\d{6}\.\d{3}Z)-(manual|scheduled|pre-migration)\.db$`)

// Backup writes a consistent copy of the live database into dir.
func (db *DB) Backup(ctx context.Context, dir string, kind Kind) (Backup, error) {
	return BackupFile(ctx, db.path, dir, kind)
}

// BackupFile backs up the database at path, which may be in use by a running server.
func BackupFile(ctx context.Context, path, dir string, kind Kind) (Backup, error) {
	if _, err := os.Stat(path); err != nil {
		return Backup{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Backup{}, err
	}
	removeStaleTemp(dir)
	conn, err := connect(path, plainPragmas)
	if err != nil {
		return Backup{}, err
	}
	defer conn.Close()

	// VACUUM INTO accepts an existing empty file, which lets us choose its permissions.
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return Backup{}, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", tmp.Name()); err != nil {
		return Backup{}, err
	}
	if err := fsutil.SyncFile(tmp.Name()); err != nil {
		return Backup{}, err
	}
	for {
		now := time.Now().UTC().Truncate(time.Millisecond)
		name := fmt.Sprintf("pavilion-%s-%s.db", now.Format(backupTime), kind)
		target := filepath.Join(dir, name)
		if _, err := os.Lstat(target); err == nil {
			time.Sleep(time.Millisecond)
			continue
		}
		if err := os.Rename(tmp.Name(), target); err != nil {
			return Backup{}, err
		}
		if err := fsutil.SyncDir(dir); err != nil {
			return Backup{}, err
		}
		info, err := os.Stat(target)
		if err != nil {
			return Backup{}, err
		}
		return Backup{Name: name, Kind: kind, Size: info.Size(), CreatedAt: now}, nil
	}
}

// removeStaleTemp deletes what interrupted backups left; younger files may belong to one that is still running.
func removeStaleTemp(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".tmp-") || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > staleTempAge {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// ListBackups returns the backups in dir, newest first.
func ListBackups(dir string) ([]Backup, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Backup{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, e := range entries {
		m := backupName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		at, err := time.Parse(backupTime, m[1])
		if err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Backup{Name: e.Name(), Kind: Kind(m[2]), Size: info.Size(), CreatedAt: at})
	}
	slices.SortFunc(out, func(a, b Backup) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// ownBackups calls fn for readable backups of this installation, newest first, without ones dated in the future.
func (db *DB) ownBackups(ctx context.Context, dir string, kind Kind, fn func(Backup) (more bool, err error)) error {
	instance, err := InstanceID(ctx, db.read)
	if err != nil {
		return err
	}
	all, err := ListBackups(dir)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, b := range all {
		if b.Kind != kind || b.CreatedAt.After(now) {
			continue
		}
		if id, err := backupInstance(ctx, filepath.Join(dir, b.Name)); err != nil || id != instance {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if more, err := fn(b); err != nil || !more {
			return err
		}
	}
	return nil
}

// LastBackup returns the newest backup of this installation.
func (db *DB) LastBackup(ctx context.Context, dir string, kind Kind) (last Backup, found bool, err error) {
	err = db.ownBackups(ctx, dir, kind, func(b Backup) (bool, error) {
		last, found = b, true
		return false, nil
	})
	return last, found, err
}

// PruneBackups removes all but the newest keep backups of one kind and this installation; keep below 1 removes nothing.
func (db *DB) PruneBackups(ctx context.Context, dir string, kind Kind, keep int) error {
	var users bool
	if err := db.read.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&users); err != nil {
		return err
	}
	// An empty database may have replaced a lost one, whose backups are then the only copy.
	if keep < 1 || !users {
		return nil
	}
	return db.ownBackups(ctx, dir, kind, func(b Backup) (bool, error) {
		if keep--; keep >= 0 {
			return true, nil
		}
		return true, os.Remove(filepath.Join(dir, b.Name))
	})
}

func backupInstance(ctx context.Context, path string) (string, error) {
	conn, err := connect(path, "mode=ro&immutable=1")
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return InstanceID(ctx, conn)
}

// Restore replaces the database at path with backup and returns where the previous one was kept, if any.
func Restore(ctx context.Context, path, backup string) (kept string, err error) {
	steps, err := loadMigrations(migrations.FS)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(backup + "-wal"); err == nil && info.Size() > 0 {
		return "", errors.New("backup has a -wal file beside it and may be incomplete; use a file made by the backup command")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	stamp := time.Now().UTC().Format(backupTime)
	incoming := path + ".restoring-" + stamp
	if err := fsutil.CopyFile(backup, incoming); err != nil {
		return "", fmt.Errorf("copy backup: %w", err)
	}
	defer removeDatabase(incoming)
	if err := verify(ctx, incoming, len(steps)); err != nil {
		return "", fmt.Errorf("backup is not usable: %w", err)
	}
	if err := fsutil.SyncFile(incoming); err != nil {
		return "", err
	}

	if _, err := os.Stat(path); err == nil {
		if err := foldJournal(ctx, path); err != nil {
			return "", err
		}
		kept = path + ".before-restore-" + stamp
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if kept != "" {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if err := keep(path+suffix, kept+suffix); err != nil {
				return "", fmt.Errorf("keep current database: %w", err)
			}
		}
		if err := fsutil.SyncDir(dir); err != nil {
			return "", err
		}
	}
	// A journal left behind would be replayed into the restored file.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return kept, err
		}
	}
	if err := os.Rename(incoming, path); err != nil {
		return kept, err
	}
	return kept, fsutil.SyncDir(dir)
}

func removeDatabase(path string) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		os.Remove(path + suffix)
	}
}

func verify(ctx context.Context, path string, latest int) error {
	conn, err := connect(path, plainPragmas)
	if err != nil {
		return err
	}
	defer conn.Close()
	var result string
	if err := conn.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("integrity check failed")
	}
	h, err := readHeader(ctx, conn)
	if err != nil {
		return err
	}
	if h.version == 0 {
		return errors.New("file is not a Pavilion database")
	}
	return h.check(latest)
}

// foldJournal merges the WAL into the main file, which SQLite only allows when nobody else has it open.
func foldJournal(ctx context.Context, path string) error {
	conn, err := connect(path, "_pragma=busy_timeout(1000)")
	if err != nil {
		return err
	}
	defer conn.Close()
	var mode string
	err = conn.QueryRowContext(ctx, "PRAGMA journal_mode = DELETE").Scan(&mode)
	if serr, ok := errors.AsType[*sqlite.Error](err); ok {
		if serr.Code()&0xff == sqlite3.SQLITE_BUSY {
			return ErrInUse
		}
		// A damaged database is the usual reason to restore, so it is kept as is.
		return nil
	}
	if err == nil && !strings.EqualFold(mode, "delete") {
		return ErrInUse
	}
	return err
}

func keep(src, dst string) error {
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if os.Link(src, dst) == nil {
		return nil
	}
	return fsutil.CopyFile(src, dst)
}
