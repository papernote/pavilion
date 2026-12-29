// Package instance keeps the database and the object store of one installation together.
package instance

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"pavilion/server/internal/database"
	"pavilion/server/internal/storage"
)

const advice = "check database_path, storage_path and that both disks are mounted, or restore the matching backup; " +
	"'pavilion-server check' shows the differences and 'pavilion-server pair' joins the two on purpose"

func mismatch(reason string) error { return fmt.Errorf("%s; %s", reason, advice) }

// Verify refuses a database and an object store that do not belong together, without changing either.
func Verify(ctx context.Context, databasePath string, store *storage.Store) error {
	marker, err := store.Instance()
	if err != nil {
		return err
	}
	conn, err := database.Inspect(ctx, databasePath)
	if errors.Is(err, database.ErrMissing) {
		objects, err := hasObjects(store)
		if err != nil {
			return err
		}
		if objects || marker != "" {
			return mismatch("there is no database, but storage_path belongs to an existing installation")
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	id, err := database.InstanceID(ctx, conn)
	if err != nil {
		return err
	}
	if id != "" && marker != "" {
		if id != marker {
			return mismatch(fmt.Sprintf("the database belongs to instance %s, but storage_path to %s", id, marker))
		}
		return nil
	}
	return related(ctx, conn, store)
}

func hasObjects(store *storage.Store) (found bool, err error) {
	err = store.Objects(func(string) bool { found = true; return false })
	return found, err
}

// related decides without IDs: random content IDs that match prove that both sides belong together.
func related(ctx context.Context, conn *sql.DB, store *storage.Store) error {
	rows, err := conn.QueryContext(ctx, `SELECT id FROM contents`)
	if err != nil {
		return err
	}
	defer rows.Close()
	listed := false
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if store.HasObject(id) {
			return nil
		}
		listed = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	stored, err := hasObjects(store)
	if err != nil {
		return err
	}
	switch {
	case listed:
		return mismatch("storage_path contains none of the files in the database")
	case stored:
		return mismatch("the database has no files, but storage_path contains some")
	}
	return nil
}

// Adopt gives both sides the same ID after Verify allowed them.
func Adopt(ctx context.Context, db *database.DB, store *storage.Store) error {
	marker, err := store.Instance()
	if err != nil {
		return err
	}
	id, err := database.InstanceID(ctx, db.Read())
	if err != nil {
		return err
	}
	if id == "" {
		if id = marker; id == "" {
			id = newID()
		}
		if err := setInstance(ctx, db, id); err != nil {
			return err
		}
	}
	if marker == id {
		return nil
	}
	return store.SetInstance(id)
}

// Pair joins a database and an object store whatever they contain.
func Pair(ctx context.Context, db *database.DB, store *storage.Store) (string, error) {
	id, err := database.InstanceID(ctx, db.Read())
	if err != nil {
		return "", err
	}
	if id == "" {
		id = newID()
	}
	if err := setInstance(ctx, db, id); err != nil {
		return "", err
	}
	return id, store.SetInstance(id)
}

func setInstance(ctx context.Context, db *database.DB, id string) error {
	return db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, database.InstanceKey, id)
		return err
	})
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
