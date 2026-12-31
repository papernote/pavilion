// Package safes stores what the interface calls vaults: an opaque index and equal-size blocks that reveal no files.
package safes

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

const (
	// maxSafes keeps all headers of a user within one value of a key rotation.
	maxSafes     = 20
	maxTransfers = 8
)

var (
	errNotFound = files.Errorf(files.NotFound, "vault not found")
	errChanged  = files.Errorf(files.Conflict, "the vault was changed elsewhere")
)

type Service struct {
	db    *database.DB
	store *storage.Store
	log   *slog.Logger
	slots *files.Slots
}

func NewService(db *database.DB, store *storage.Store, log *slog.Logger) *Service {
	return &Service{db: db, store: store, log: log, slots: files.NewSlots(maxTransfers)}
}

type Safe struct {
	ID       string
	Header   []byte
	Revision int64
}

// List returns the safes of a user without their indexes.
func (s *Service) List(ctx context.Context, userID string) ([]Safe, error) {
	rows, err := s.db.Read().QueryContext(ctx, `SELECT id, header, revision FROM safes WHERE user_id = ? AND deleted = 0 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Safe
	for rows.Next() {
		var f Safe
		if err := rows.Scan(&f.ID, &f.Header, &f.Revision); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func load(ctx context.Context, q files.Querier, userID, id string) (Safe, error) {
	f := Safe{ID: id}
	err := q.QueryRowContext(ctx, `SELECT header, revision FROM safes WHERE id = ? AND user_id = ? AND deleted = 0`, id, userID).Scan(&f.Header, &f.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return Safe{}, errNotFound
	}
	return f, err
}

// IndexSize tells how much memory Get will need.
func (s *Service) IndexSize(ctx context.Context, userID, id string) (n int64, err error) {
	err = s.db.Read().QueryRowContext(ctx, `SELECT length(index_envelope) FROM safes WHERE id = ? AND user_id = ? AND deleted = 0`, id, userID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errNotFound
	}
	return n, err
}

// Get returns a safe and the index that belongs to its revision.
func (s *Service) Get(ctx context.Context, userID, id string) (f Safe, index []byte, err error) {
	f.ID = id
	err = s.db.Read().QueryRowContext(ctx, `SELECT header, revision, index_envelope FROM safes WHERE id = ? AND user_id = ? AND deleted = 0`,
		id, userID).Scan(&f.Header, &f.Revision, &index)
	if errors.Is(err, sql.ErrNoRows) {
		err = errNotFound
	}
	return f, index, err
}

type New struct {
	ID           string
	VaultVersion int64
	Header       []byte
	Index        []byte
}

// Create adds a safe; repeating it with the same fields returns the existing one.
func (s *Service) Create(ctx context.Context, actor files.Actor, n New) (Safe, error) {
	var out Safe
	err := files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		var owner string
		var header []byte
		var deleted bool
		err := tx.QueryRowContext(ctx, `SELECT user_id, header, revision, deleted FROM safes WHERE id = ?`, n.ID).Scan(&owner, &header, &out.Revision, &deleted)
		if err == nil {
			if owner != actor.UserID || deleted || !bytes.Equal(header, n.Header) {
				return files.ErrIDInUse
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := files.CheckVaultVersion(ctx, tx, actor.UserID, n.VaultVersion); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM safes WHERE user_id = ? AND deleted = 0`, actor.UserID).Scan(&count); err != nil {
			return err
		}
		if count >= maxSafes {
			return files.Errorf(files.Invalid, "an account can hold at most 20 vaults")
		}
		if err := files.CheckQuota(ctx, tx, actor.UserID, files.NodeSize(n.Header, n.Index), 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO safes (id, user_id, header, index_envelope) VALUES (?, ?, ?, ?)`,
			n.ID, actor.UserID, n.Header, n.Index); err != nil {
			return err
		}
		out.Revision = 1
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "safe_created", IP: actor.IP})
	})
	out.ID, out.Header = n.ID, n.Header
	return out, err
}

// ReplaceHeader fails when another device changed the header first, so no old password returns.
func (s *Service) ReplaceHeader(ctx context.Context, p identity.Principal, id string, previous, header []byte) error {
	return files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		f, err := load(ctx, tx, p.UserID, id)
		if err != nil {
			return err
		}
		if bytes.Equal(f.Header, header) {
			return nil
		}
		if !bytes.Equal(f.Header, previous) {
			return errChanged
		}
		_, err = tx.ExecContext(ctx, `UPDATE safes SET header = ? WHERE id = ?`, header, id)
		return err
	})
}

// Add and Remove list the block IDs that the new index gains and drops.
type IndexChange struct {
	Revision int64
	Index    []byte
	Add      []string
	Remove   []string
}

// SaveIndex returns the new revision; repeating the latest change returns the same one.
func (s *Service) SaveIndex(ctx context.Context, p identity.Principal, id string, c IndexChange) (int64, error) {
	err := files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		f, err := load(ctx, tx, p.UserID, id)
		if err != nil {
			return err
		}
		var current []byte
		if err := tx.QueryRowContext(ctx, `SELECT index_envelope FROM safes WHERE id = ?`, id).Scan(&current); err != nil {
			return err
		}
		if f.Revision == c.Revision+1 && bytes.Equal(current, c.Index) {
			return nil
		}
		if f.Revision != c.Revision {
			return errChanged
		}
		if err := files.CheckQuota(ctx, tx, p.UserID, int64(len(c.Index)-len(current)), 0); err != nil {
			return err
		}
		if err := keepBlocks(ctx, tx, id, c.Add); err != nil {
			return err
		}
		if err := dropBlocks(ctx, tx, id, c.Remove, `true`); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE safes SET index_envelope = ?, revision = revision + 1 WHERE id = ?`, c.Index, id)
		return err
	})
	if err != nil {
		return 0, err
	}
	if len(c.Remove) > 0 {
		s.purgeOrLog(ctx, `safe_id = ?`, id)
	}
	return c.Revision + 1, nil
}

// Hides the safe at once; Purge finishes removing its blocks after an interruption.
func (s *Service) Delete(ctx context.Context, actor files.Actor, id string) error {
	if err := files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		if _, err := load(ctx, tx, actor.UserID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE safes SET deleted = 1, header = x'', index_envelope = x'' WHERE id = ?`, id); err != nil {
			return err
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "safe_deleted", IP: actor.IP})
	}); err != nil {
		return err
	}
	if err := s.purgeSafe(context.WithoutCancel(ctx), id); err != nil {
		s.log.Warn("a deleted vault will be removed later", "error", err)
	}
	return nil
}

func jsonList(ids []string) string {
	if ids == nil {
		return "[]"
	}
	list, _ := json.Marshal(ids)
	return string(list)
}

// Purge removes blocks that no index took in time and the rest of deleted safes; run it periodically.
func (s *Service) Purge(ctx context.Context) error {
	if err := s.purgeDeleted(ctx, `SELECT id FROM safes WHERE deleted = 1`); err != nil {
		return err
	}
	return s.purge(ctx, `expires_at <= ?`, time.Now().UnixMilli())
}

func (s *Service) purgeDeleted(ctx context.Context, query string, args ...any) error {
	rows, err := s.db.Read().QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.purgeSafe(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// DeleteAll removes the safes of a user who can no longer change them.
func (s *Service) DeleteAll(ctx context.Context, userID string) error {
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE safes SET deleted = 1, header = x'', index_envelope = x'' WHERE user_id = ? AND deleted = 0`, userID)
		return err
	}); err != nil {
		return err
	}
	return s.purgeDeleted(ctx, `SELECT id FROM safes WHERE deleted = 1 AND user_id = ?`, userID)
}

func (s *Service) purgeSafe(ctx context.Context, id string) error {
	if err := s.purge(ctx, `safe_id = ? AND safe_id IN (SELECT id FROM safes WHERE deleted = 1)`, id); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		// A block upload that was still running keeps the safe until the next run.
		_, err := tx.ExecContext(ctx, `DELETE FROM safes WHERE id = ?1 AND deleted = 1 AND NOT EXISTS (SELECT 1 FROM safe_blocks WHERE safe_id = ?1)`, id)
		return err
	})
}

func (s *Service) purgeOrLog(ctx context.Context, condition string, arg any) {
	err := s.purge(context.WithoutCancel(ctx), `expires_at <= 0 AND `+condition, arg)
	if err != nil {
		s.log.Warn("removed vault blocks will be deleted later", "error", err)
	}
}
