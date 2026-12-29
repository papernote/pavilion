// Package folders changes the tree: folders, moves, trash and permanent deletion.
package folders

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

type Service struct {
	db    *database.DB
	store *storage.Store
	log   *slog.Logger
}

func NewService(db *database.DB, store *storage.Store, log *slog.Logger) *Service {
	return &Service{db: db, store: store, log: log}
}

type NewFolder struct {
	ID           string
	ParentID     *string
	VaultVersion int64
	KeyEnvelope  []byte
	MetaEnvelope []byte
}

func (s *Service) Create(ctx context.Context, p identity.Principal, f NewFolder) (files.Node, error) {
	var out files.Node
	userID := p.UserID
	err := files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		existing, found, err := files.FindForCreate(ctx, tx, userID, f.ID)
		if err != nil {
			return err
		}
		if found {
			if existing.Kind != files.KindFolder || !files.SameParent(existing.ParentID, f.ParentID) ||
				!bytes.Equal(existing.KeyEnvelope, f.KeyEnvelope) || !bytes.Equal(existing.MetaEnvelope, f.MetaEnvelope) {
				return files.ErrIDInUse
			}
			out = existing
			return nil
		}
		if err := files.CheckVaultVersion(ctx, tx, userID, f.VaultVersion); err != nil {
			return err
		}
		if err := files.CheckParent(ctx, tx, userID, f.ParentID, ""); err != nil {
			return err
		}
		if err := files.CheckQuota(ctx, tx, userID, files.NodeSize(f.KeyEnvelope, f.MetaEnvelope), 1); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		_, err = tx.ExecContext(ctx, `INSERT INTO nodes (id, user_id, parent_id, kind, key_envelope, meta_envelope, created_at, updated_at)
			VALUES (?, ?, ?, 'folder', ?, ?, ?, ?)`, f.ID, userID, f.ParentID, f.KeyEnvelope, f.MetaEnvelope, now, now)
		if err != nil {
			return err
		}
		out, err = files.Load(ctx, tx, userID, f.ID)
		return err
	})
	return out, err
}

// Change holds the fields to update; nil fields stay as they are.
type Change struct {
	Revision     int64
	MetaEnvelope []byte
	Move         bool
	ParentID     *string // target of Move, nil for the root
	Starred      *bool
}

func (s *Service) Update(ctx context.Context, p identity.Principal, id string, c Change) (files.Node, error) {
	return s.change(ctx, p, id, func(tx *sql.Tx, n *files.Node) error {
		if n.TrashedAt != nil {
			return files.Errorf(files.Conflict, "the file or folder is in the trash")
		}
		if n.Revision != c.Revision {
			return files.Errorf(files.Conflict, "the file or folder was changed elsewhere")
		}
		if c.Move {
			if err := files.CheckParent(ctx, tx, p.UserID, c.ParentID, id); err != nil {
				return err
			}
			n.ParentID = c.ParentID
		}
		if c.MetaEnvelope != nil {
			if err := files.CheckQuota(ctx, tx, p.UserID, int64(len(c.MetaEnvelope)-len(n.MetaEnvelope)), 0); err != nil {
				return err
			}
			n.MetaEnvelope = c.MetaEnvelope
		}
		if c.Starred != nil {
			n.Starred = *c.Starred
		}
		if c.Move || c.MetaEnvelope != nil {
			n.UpdatedAt = time.Now().UnixMilli()
		}
		return nil
	})
}

// Trash hides a node and everything below it; repeating it changes nothing.
func (s *Service) Trash(ctx context.Context, p identity.Principal, id string) (files.Node, error) {
	return s.change(ctx, p, id, func(_ *sql.Tx, n *files.Node) error {
		if n.TrashedAt != nil {
			return errUnchanged
		}
		now := time.Now().UnixMilli()
		n.TrashedAt = &now
		return nil
	})
}

// Restore returns a node to its folder, or to the root when that folder is not available.
func (s *Service) Restore(ctx context.Context, p identity.Principal, id string) (files.Node, error) {
	return s.change(ctx, p, id, func(tx *sql.Tx, n *files.Node) error {
		if n.TrashedAt == nil {
			return errUnchanged
		}
		n.TrashedAt = nil
		err := files.CheckParent(ctx, tx, p.UserID, n.ParentID, id)
		if files.Is(err, files.Conflict) || files.Is(err, files.NotFound) {
			n.ParentID = nil
			return nil
		}
		return err
	})
}

var errUnchanged = errors.New("node is already in the requested state")

func (s *Service) change(ctx context.Context, p identity.Principal, id string, edit func(*sql.Tx, *files.Node) error) (files.Node, error) {
	var out files.Node
	userID := p.UserID
	err := files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		n, err := files.Load(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		if err := edit(tx, &n); err == errUnchanged {
			out = n
			return nil
		} else if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, meta_envelope = ?, starred = ?, trashed_at = ?,
			updated_at = ?, revision = revision + 1 WHERE id = ? AND user_id = ?`,
			n.ParentID, n.MetaEnvelope, n.Starred, n.TrashedAt, n.UpdatedAt, id, userID)
		if err != nil {
			return err
		}
		out, err = files.Load(ctx, tx, userID, id)
		return err
	})
	return out, err
}

// Delete permanently removes a trashed node with everything below it.
func (s *Service) Delete(ctx context.Context, actor files.Actor, id string) error {
	return s.purge(ctx, actor, "node_deleted", "node "+id, func(tx *sql.Tx) error {
		n, err := files.Load(ctx, tx, actor.UserID, id)
		if err == nil && n.TrashedAt == nil {
			return files.Errorf(files.Conflict, "only trashed files and folders can be deleted")
		}
		return err
	}, `id = ?2`, id)
}

// EmptyTrash permanently removes what was trashed at or before the given time, so nothing the user has not seen is lost.
func (s *Service) EmptyTrash(ctx context.Context, actor files.Actor, before int64) error {
	return s.purge(ctx, actor, "trash_emptied", "trash", func(*sql.Tx) error { return nil }, `trashed_at <= ?2`, before)
}

func (s *Service) purge(ctx context.Context, actor files.Actor, event, what string, check func(*sql.Tx) error, roots string, args ...any) error {
	doomed := `WITH RECURSIVE doomed(id) AS (
		SELECT id FROM nodes WHERE user_id = ?1 AND ` + roots + `
		UNION
		SELECT n.id FROM doomed CROSS JOIN nodes n ON n.user_id = ?1 AND n.parent_id = doomed.id
	) `
	args = append([]any{actor.UserID}, args...)
	contentQuery := doomed + `SELECT DISTINCT content_id FROM nodes
		WHERE id IN (SELECT id FROM doomed) AND content_id IS NOT NULL`
	expected, err := contentIDs(ctx, s.db.Read(), contentQuery, args)
	if err != nil {
		return err
	}
	times, err := files.ReadObjectTimes(ctx, s.store, expected)
	if err != nil {
		return err
	}
	var released []string
	err = files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		if err := check(tx); err != nil {
			return err
		}
		contents, err := contentIDs(ctx, tx, contentQuery, args)
		if err != nil {
			return err
		}
		// One statement, because parents and children refer to each other.
		res, err := tx.ExecContext(ctx, doomed+`DELETE FROM nodes WHERE id IN (SELECT id FROM doomed)`, args...)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		for _, id := range contents {
			free, err := files.ReleaseContent(ctx, tx, actor.UserID, id, times)
			if err != nil {
				return err
			}
			if free {
				released = append(released, id)
			}
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: event, IP: actor.IP,
			Detail: fmt.Sprintf("%s, %d items", what, count)})
	})
	if err != nil {
		return err
	}
	files.Purge(ctx, s.db, s.store, s.log, released)
	return nil
}

func contentIDs(ctx context.Context, q files.Querier, query string, args []any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
