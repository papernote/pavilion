package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
)

type migration struct {
	version int
	name    string
	sql     string
}

var migrationName = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)

func loadMigrations(source fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return nil, err
	}
	var steps []migration
	for _, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %q has an invalid name", e.Name())
		}
		version, _ := strconv.Atoi(m[1])
		if version != len(steps)+1 {
			return nil, fmt.Errorf("migration %q is out of sequence, expected %04d", e.Name(), len(steps)+1)
		}
		body, err := fs.ReadFile(source, e.Name())
		if err != nil {
			return nil, err
		}
		steps = append(steps, migration{version, e.Name(), string(body)})
	}
	if len(steps) == 0 {
		return nil, errors.New("no migrations found")
	}
	return steps, nil
}

func migrate(ctx context.Context, path, backupDir string, steps []migration) error {
	conn, err := connect(path, migratePragmas)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)

	h, err := readHeader(ctx, conn)
	if err != nil {
		return fmt.Errorf("read database: %w", err)
	}
	if err := h.check(len(steps)); err != nil {
		return err
	}
	if h.version == len(steps) {
		return nil
	}
	if h.version > 0 {
		if _, err := BackupFile(ctx, path, backupDir, KindPreMigration); err != nil {
			return fmt.Errorf("back up before migrating: %w", err)
		}
	}
	for _, step := range steps[h.version:] {
		if err := apply(ctx, conn, step); err != nil {
			return fmt.Errorf("migration %s: %w", step.name, err)
		}
	}
	return nil
}

func apply(ctx context.Context, conn *sql.DB, step migration) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Another process may have migrated while this one waited for the lock.
	h, err := readHeader(ctx, tx)
	if err != nil {
		return err
	}
	if h.version >= step.version {
		return nil
	}
	if _, err := tx.ExecContext(ctx, step.sql); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	broken := rows.Next()
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if broken {
		return errors.New("foreign key violations after migration")
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d; PRAGMA application_id = %d", step.version, applicationID)); err != nil {
		return err
	}
	return tx.Commit()
}
