package instance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/storage"
)

// Report compares the database with the stored objects.
type Report struct {
	DatabaseID   string
	StorageID    string
	Users        int
	Contents     int
	Objects      int
	Missing      []Lost
	Damaged      []Lost
	Unreferenced []string
	Miscounted   []files.Count
}

// Lost is a content that the database lists but that cannot be read completely.
type Lost struct {
	ContentID string
	Username  string
}

// Check only reads, so it may run beside a live server.
func Check(ctx context.Context, databasePath string, store *storage.Store) (Report, error) {
	var r Report
	conn, err := database.Inspect(ctx, databasePath)
	if err != nil {
		return r, err
	}
	defer conn.Close()
	if r.DatabaseID, err = database.InstanceID(ctx, conn); err != nil {
		return r, err
	}
	if r.StorageID, err = store.Instance(); err != nil {
		return r, err
	}
	// Objects come first, because a live server registers contents after storing them.
	unknown := map[string]bool{}
	if err := store.Objects(func(id string) bool { unknown[id] = true; return ctx.Err() == nil }); err != nil {
		return r, err
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	r.Objects = len(unknown)
	if err := r.contents(ctx, conn, store, unknown); err != nil {
		return r, err
	}
	for id := range unknown {
		used, err := referenced(ctx, conn, id)
		if err != nil {
			return r, err
		}
		if !used && store.HasObject(id) {
			r.Unreferenced = append(r.Unreferenced, id)
		}
	}
	slices.Sort(r.Unreferenced)
	counts, err := files.Recount(ctx, conn)
	if err != nil {
		return r, err
	}
	r.Users = len(counts)
	for _, c := range counts {
		if !c.Correct() {
			r.Miscounted = append(r.Miscounted, c)
		}
	}
	return r, nil
}

// Doubt explains why the database may be a wrong or an outdated one, or returns "".
func (r *Report) Doubt() string {
	switch {
	case r.Users == 0:
		return "the database has no users"
	case r.Contents == 0:
		return "the database lists no contents"
	case len(r.Missing) > 0:
		return fmt.Sprintf("%d contents that the database lists are missing from storage_path", len(r.Missing))
	}
	return ""
}

// Unreferenced lists the objects that DeleteUnreferenced may remove.
type Unreferenced struct {
	IDs   []string
	Bytes int64
	Young int
}

// OldUnreferenced measures the unreferenced objects of a report and leaves out those younger than a day.
func OldUnreferenced(ctx context.Context, r Report, store *storage.Store) (Unreferenced, error) {
	var u Unreferenced
	for _, id := range r.Unreferenced {
		at, err := store.ObjectTime(id)
		if err != nil {
			return u, err
		}
		if time.Since(at) < storage.MinSweepAge {
			u.Young++
			continue
		}
		size, err := store.ObjectSize(ctx, id)
		if err != nil {
			return u, err
		}
		u.IDs = append(u.IDs, id)
		u.Bytes += size
	}
	return u, nil
}

// DeleteUnreferenced removes objects for good; the caller must hold Lock.
func DeleteUnreferenced(ctx context.Context, databasePath string, store *storage.Store, ids []string) (deleted int, err error) {
	conn, err := database.Inspect(ctx, databasePath)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	for _, id := range ids {
		used, err := referenced(ctx, conn, id)
		if err != nil {
			return deleted, err
		}
		if used {
			continue
		}
		if err := store.Delete(id); err != nil {
			return deleted, err
		}
		deleted++
	}
	return deleted, store.CleanObjectTemp()
}

func (r *Report) contents(ctx context.Context, conn *sql.DB, store *storage.Store, unknown map[string]bool) error {
	rows, err := conn.QueryContext(ctx, `SELECT c.id, u.username, c.encrypted_size, c.chunk_size, c.chunk_count
		FROM contents c JOIN users u ON u.id = c.user_id
		UNION ALL SELECT b.id, u.username, ?, ?, ? FROM safe_blocks b JOIN users u ON u.id = b.user_id WHERE b.stored = 1`,
		files.BlockLayout.EncryptedSize, files.BlockLayout.ChunkSize, files.BlockLayout.ChunkCount)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l Lost
		var layout files.Layout
		if err := rows.Scan(&l.ContentID, &l.Username, &layout.EncryptedSize, &layout.ChunkSize, &layout.ChunkCount); err != nil {
			return err
		}
		r.Contents++
		delete(unknown, l.ContentID)
		// Some backup tools skip the empty directory of an empty file, which loses nothing.
		if layout.ChunkCount == 0 {
			continue
		}
		err := store.Verify(l.ContentID, layout.RecordSizes())
		if err == nil {
			continue
		}
		if !errors.Is(err, storage.ErrNotFound) && !errors.Is(err, storage.ErrIncomplete) {
			return err
		}
		// A live server may have deleted the content in the meantime.
		if used, err := referenced(ctx, conn, l.ContentID); err != nil {
			return err
		} else if !used {
			r.Contents--
			continue
		}
		if errors.Is(err, storage.ErrNotFound) {
			r.Missing = append(r.Missing, l)
		} else {
			r.Damaged = append(r.Damaged, l)
		}
	}
	return rows.Err()
}

func referenced(ctx context.Context, conn *sql.DB, id string) (used bool, err error) {
	err = conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM contents WHERE id = ?1)
		OR EXISTS (SELECT 1 FROM uploads WHERE content_id = ?1) OR EXISTS (SELECT 1 FROM safe_blocks WHERE id = ?1)`, id).Scan(&used)
	return used, err
}
