// Package folders changes the tree: folders, moves, trash and permanent deletion.
package folders

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/sharing"
	"pavilion/server/internal/storage"
	"pavilion/server/internal/users"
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

// Nil fields stay unchanged.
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
	var discount int64
	restore := func(tx *sql.Tx, n *files.Node) (err error) {
		if n.TrashedAt == nil {
			return errUnchanged
		}
		if discount, err = users.TrashDiscount(ctx, tx, p.UserID); err != nil {
			return err
		}
		n.TrashedAt = nil
		err = files.CheckParent(ctx, tx, p.UserID, n.ParentID, id)
		if files.Is(err, files.Conflict) || files.Is(err, files.NotFound) {
			n.ParentID = nil
			return nil
		}
		return err
	}
	return s.change(ctx, p, id, restore, func(tx *sql.Tx) error {
		return files.CheckRestore(ctx, tx, p.UserID, discount)
	})
}

var errUnchanged = errors.New("node is already in the requested state")

func (s *Service) change(ctx context.Context, p identity.Principal, id string, edit func(*sql.Tx, *files.Node) error, checks ...func(*sql.Tx) error) (files.Node, error) {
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
		leave, err := sharing.Follow(ctx, tx, userID, id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, meta_envelope = ?, starred = ?, trashed_at = ?,
			updated_at = ?, revision = revision + 1 WHERE id = ? AND user_id = ?`,
			n.ParentID, n.MetaEnvelope, n.Starred, n.TrashedAt, n.UpdatedAt, id, userID)
		if err != nil {
			return err
		}
		if err := leave(n.TrashedAt != nil); err != nil {
			return err
		}
		for _, check := range checks {
			if err := check(tx); err != nil {
				return err
			}
		}
		out, err = files.Load(ctx, tx, userID, id)
		return err
	})
	return out, err
}
