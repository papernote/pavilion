package files

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"

	"pavilion/server/internal/database"
	"pavilion/server/internal/storage"
)

const purgeBatch = 200

// ObjectTimes identifies stored objects; it is filled before a transaction, so that a slow disk does not block the database.
type ObjectTimes struct {
	store *storage.Store
	known map[string]int64
}

func ReadObjectTimes(ctx context.Context, store *storage.Store, contentIDs []string) (ObjectTimes, error) {
	t := ObjectTimes{store, make(map[string]int64, len(contentIDs))}
	for _, id := range contentIDs {
		if err := ctx.Err(); err != nil {
			return t, err
		}
		t.known[id] = objectTime(store, id)
	}
	return t, nil
}

func objectTime(store *storage.Store, id string) int64 {
	at, err := store.ObjectTime(id)
	if err != nil {
		return 0
	}
	return at.UnixNano()
}

func (t ObjectTimes) of(id string) int64 {
	if at, ok := t.known[id]; ok {
		return at
	}
	return objectTime(t.store, id)
}

// ReleaseContent deletes the contents row when no node uses it and marks its objects for Purge.
func ReleaseContent(ctx context.Context, tx *sql.Tx, userID, contentID string, times ObjectTimes) (bool, error) {
	res, err := tx.ExecContext(ctx, `DELETE FROM contents WHERE id = ? AND user_id = ?
		AND NOT EXISTS (SELECT 1 FROM nodes WHERE content_id = contents.id)`, contentID, userID)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO released_contents (id, object_time) VALUES (?, ?)
		ON CONFLICT (id) DO UPDATE SET object_time = excluded.object_time`, contentID, times.of(contentID))
	return true, err
}

// Purge deletes the objects of released contents; PurgeReleased retries whatever fails here.
func Purge(ctx context.Context, db *database.DB, store *storage.Store, log *slog.Logger, contentIDs []string) {
	// A disconnected client must not leave work for later.
	ctx = context.WithoutCancel(ctx)
	for len(contentIDs) > 0 {
		batch := contentIDs[:min(len(contentIDs), purgeBatch)]
		contentIDs = contentIDs[len(batch):]
		var done []string
		for _, id := range batch {
			finished, err := purge(ctx, db, store, id)
			if err != nil {
				log.Warn("content could not be removed yet", "content_id", id, "error", err)
			} else if finished {
				done = append(done, id)
			} else if store.FirstKept(id) {
				log.Warn("a deleted content is kept, because its object is not the one that was deleted", "content_id", id)
			}
		}
		if len(done) == 0 {
			continue
		}
		list, _ := json.Marshal(done)
		if err := db.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `DELETE FROM released_contents WHERE id IN (SELECT value FROM json_each(?))`, string(list))
			return err
		}); err != nil {
			log.Warn("removed contents will be checked again", "error", err)
		}
	}
}

// purge deletes one object; finished is false when another object has taken its place.
func purge(ctx context.Context, db *database.DB, store *storage.Store, id string) (finished bool, err error) {
	defer store.LockContent(id)()
	var released int64
	var used bool
	err = db.Read().QueryRowContext(ctx, `SELECT object_time, EXISTS (SELECT 1 FROM contents WHERE id = ?1)
		OR EXISTS (SELECT 1 FROM uploads WHERE content_id = ?1) OR EXISTS (SELECT 1 FROM nodes WHERE content_id = ?1)
		FROM released_contents WHERE id = ?1`, id).Scan(&released, &used)
	if errors.Is(err, sql.ErrNoRows) || err == nil && used {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	at, err := store.ObjectTime(id)
	if errors.Is(err, storage.ErrNotFound) && !errors.Is(err, storage.ErrDetached) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if released != 0 && at.UnixNano() != released {
		return false, nil
	}
	return true, store.Delete(id)
}

// PurgeReleased finishes deletions that a crash or a failing disk interrupted; run it periodically.
func PurgeReleased(ctx context.Context, db *database.DB, store *storage.Store, log *slog.Logger) error {
	rows, err := db.Read().QueryContext(ctx, `SELECT id FROM released_contents`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	Purge(ctx, db, store, log, ids)
	return store.CleanDeleted()
}
