// Package database owns the SQLite connection, migrations, backups and restores.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"pavilion/server/migrations"
)

const (
	// applicationID is "PVLN" and marks the file as a Pavilion database.
	applicationID = 0x50564c4e
	maxReaders    = 8
	maxBulk       = 8

	readerPragmas = "_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=query_only(1)"
	// FULL keeps a deleted row from reappearing after a power loss once its objects are gone.
	writerPragmas = "_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=journal_size_limit(67108864)"
	// Foreign keys stay off here because table rebuilds need it; each migration checks them before commit.
	migratePragmas = "_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=foreign_keys(0)&_pragma=synchronous(FULL)"
	plainPragmas   = "_pragma=busy_timeout(10000)"
)

// ErrMissing means there is no database at the path, or only an empty file.
var ErrMissing = errors.New("database does not exist or is empty")

// ErrNewerSchema means the database was written by a newer server.
var ErrNewerSchema = errors.New("database schema is newer than this server supports; install a newer version")

// DB has one serialized writer connection and a pool of read-only connections.
type DB struct {
	read    *sql.DB
	bulk    *sql.DB
	write   *sql.DB
	path    string
	version int
}

// Open creates or migrates the database at path, backing it up into backupDir before any migration.
func Open(ctx context.Context, path, backupDir string) (*DB, error) {
	return open(ctx, path, backupDir, migrations.FS)
}

func open(ctx context.Context, path, backupDir string, source fs.FS) (*DB, error) {
	steps, err := loadMigrations(source)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// SQLite would create the file with the umask's permissions.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()

	if err := migrate(ctx, path, backupDir, steps); err != nil {
		return nil, err
	}

	db := &DB{path: path, version: len(steps)}
	if db.write, err = connect(path, writerPragmas); err != nil {
		return nil, err
	}
	db.write.SetMaxOpenConns(1)
	if db.read, err = connect(path, readerPragmas); err != nil {
		db.write.Close()
		return nil, err
	}
	db.read.SetMaxOpenConns(maxReaders)
	db.read.SetMaxIdleConns(maxReaders)
	if db.bulk, err = connect(path, readerPragmas); err != nil {
		db.read.Close()
		db.write.Close()
		return nil, err
	}
	db.bulk.SetMaxOpenConns(maxBulk)
	// The writer connects first so that WAL mode is set before any reader opens the file.
	if err := errors.Join(db.write.PingContext(ctx), db.read.PingContext(ctx)); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func connect(path, params string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Path: filepath.ToSlash(abs)}
	return sql.Open("sqlite", "file:"+u.EscapedPath()+"?"+params)
}

// Read returns the read-only pool.
func (db *DB) Read() *sql.DB { return db.read }

// Bulk is a separate read-only pool for long lists, so that they cannot block other reads.
func (db *DB) Bulk() *sql.DB { return db.bulk }

// Write runs fn in an immediate transaction and commits when it returns nil; fn must only use tx.
func (db *DB) Write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := db.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// SchemaVersion returns the number of the last applied migration.
func (db *DB) SchemaVersion() int { return db.version }

// Ping checks that the database can still be read.
func (db *DB) Ping(ctx context.Context) error {
	var n int
	return db.read.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&n)
}

func (db *DB) Close() error {
	return errors.Join(db.bulk.Close(), db.read.Close(), db.write.Close())
}

// Inspect opens an existing database for reading without creating or migrating it.
func Inspect(ctx context.Context, path string) (*sql.DB, error) {
	steps, err := loadMigrations(migrations.FS)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || err == nil && info.Size() == 0 {
		return nil, ErrMissing
	} else if err != nil {
		return nil, err
	}
	conn, err := connect(path, readerPragmas)
	if err != nil {
		return nil, err
	}
	h, err := readHeader(ctx, conn)
	if err == nil {
		err = h.check(len(steps))
	}
	if err == nil && h.version == 0 {
		err = ErrMissing
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// InstanceKey is the settings row with the random ID that is also stored in storage_path.
const InstanceKey = "instance_id"

// InstanceID returns the ID of the installation, or "" for a database that has none yet.
func InstanceID(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", InstanceKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

type header struct {
	version int
	appID   int
	tables  int
}

func readHeader(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (header, error) {
	var h header
	err := errors.Join(
		q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&h.version),
		q.QueryRowContext(ctx, "PRAGMA application_id").Scan(&h.appID),
		q.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&h.tables),
	)
	return h, err
}

func (h header) check(latest int) error {
	if h.tables == 0 && h.version == 0 {
		return nil
	}
	if h.appID != applicationID {
		return errors.New("file is not a Pavilion database")
	}
	if h.version > latest {
		return fmt.Errorf("%w (found %d, supported %d)", ErrNewerSchema, h.version, latest)
	}
	return nil
}
