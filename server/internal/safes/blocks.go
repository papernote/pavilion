package safes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

const (
	blockLifetime = 24 * time.Hour
	purgeBatch    = 1000
)

// blockQuota is also written in the triggers that maintain users.used_bytes.
const blockQuota = files.ContentOverhead + files.BlockSize

var errBlockNotFound = files.Errorf(files.NotFound, "block not found")

// keepBlocks takes stored blocks out of expiry and fails unless every one of them was waiting for it.
func keepBlocks(ctx context.Context, tx *sql.Tx, safeID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE safe_blocks SET expires_at = NULL WHERE id IN (SELECT value FROM json_each(?))
		AND +safe_id = ? AND stored = 1 AND expires_at > 0`, jsonList(ids), safeID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != int64(len(ids)) {
		return files.Errorf(files.Conflict, "some blocks are not stored; upload them again")
	}
	return nil
}

// dropBlocks marks blocks for purge, which happens in batches outside of the transaction.
func dropBlocks(ctx context.Context, tx *sql.Tx, safeID string, ids []string, condition string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE safe_blocks SET expires_at = 0 WHERE id IN (SELECT value FROM json_each(?)) AND +safe_id = ? AND `+condition,
		jsonList(ids), safeID)
	return err
}

// Discard drops blocks of a cancelled upload; those that an index refers to stay.
func (s *Service) Discard(ctx context.Context, p identity.Principal, id string, blocks []string) error {
	err := files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		if _, err := load(ctx, tx, p.UserID, id); err != nil {
			return err
		}
		return dropBlocks(ctx, tx, id, blocks, `expires_at IS NOT NULL`)
	})
	if err == nil {
		s.purgeOrLog(ctx, `safe_id = ?`, id)
	}
	return err
}

// PutBlock stores one block; length is the announced body length, or negative when unknown.
func (s *Service) PutBlock(ctx context.Context, p identity.Principal, safeID, id string, body io.Reader, length int64, sum [sha256.Size]byte) (err error) {
	if length >= 0 && length != files.BlockSize {
		return files.Errorf(files.Invalid, fmt.Sprintf("a block must be %d bytes", files.BlockSize))
	}
	release, ok := s.slots.Try(p.UserID)
	if !ok {
		return files.Errorf(files.Busy, "too many block uploads at the same time")
	}
	defer release()
	stored, err := s.reserve(ctx, p, safeID, id)
	if err != nil {
		return err
	}
	if stored {
		same, err := s.store.Matches(id, 0, files.BlockSize, sum)
		if err == nil && !same {
			err = files.ErrIDInUse
		}
		return err
	}
	orphaned := false
	defer func() {
		if err != nil {
			s.unreserve(ctx, id)
		}
		if orphaned {
			files.Purge(ctx, s.db, s.store, s.log, []string{id})
		}
	}()
	source := &files.TrackedReader{Source: body}
	staged, err := s.store.Stage(source, files.BlockSize, sum)
	switch {
	case errors.Is(err, storage.ErrSize):
		return files.Errorf(files.Invalid, fmt.Sprintf("a block must be %d bytes", files.BlockSize))
	case errors.Is(err, storage.ErrChecksum):
		return files.Errorf(files.Invalid, "block does not match X-Chunk-SHA256")
	case source.Err != nil:
		return files.Errorf(files.Invalid, "block could not be read completely")
	case err != nil:
		return fmt.Errorf("store block: %w", err)
	}
	defer staged.Discard()

	// From here a disconnected client must not separate the file from its row.
	ctx = context.WithoutCancel(ctx)
	defer s.store.LockContent(id)()
	if err := s.publish(ctx, id, staged, sum); err != nil {
		return err
	}
	if err := files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE safe_blocks SET stored = 1 WHERE id = ? AND expires_at > 0`, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 1 {
			return err
		}
		// The reservation ended meanwhile, so the object has no owner.
		orphaned = true
		return files.MarkReleased(ctx, tx, []string{id}, files.ObjectTimes{})
	}); err != nil {
		return err
	}
	if orphaned {
		return errBlockNotFound
	}
	return nil
}

// reserve counts the block towards the quota before any of it is written.
func (s *Service) reserve(ctx context.Context, p identity.Principal, safeID, id string) (stored bool, err error) {
	err = files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		if _, err := load(ctx, tx, p.UserID, safeID); err != nil {
			return err
		}
		now := time.Now()
		expires := now.Add(blockLifetime).UnixMilli()
		// A long upload keeps its earlier blocks alive, but only writes to them twice a day.
		if _, err := tx.ExecContext(ctx, `UPDATE safe_blocks SET expires_at = ?1 WHERE safe_id = ?2 AND expires_at > 0 AND expires_at < ?3`,
			expires, safeID, now.Add(blockLifetime/2).UnixMilli()); err != nil {
			return err
		}
		var owner string
		var dropped bool
		err := tx.QueryRowContext(ctx, `SELECT safe_id, stored, expires_at IS 0 FROM safe_blocks WHERE id = ?`, id).Scan(&owner, &stored, &dropped)
		if err == nil {
			if owner != safeID || dropped {
				return files.ErrIDInUse
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM contents WHERE id = ?1)
			OR EXISTS (SELECT 1 FROM uploads WHERE content_id = ?1)`, id).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return files.ErrIDInUse
		}
		if err := files.CheckQuota(ctx, tx, p.UserID, blockQuota, 0); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO safe_blocks (id, safe_id, user_id, expires_at) VALUES (?, ?, ?, ?)`, id, safeID, p.UserID, expires)
		return err
	})
	return stored, err
}

// unreserve gives the quota back at once instead of when the block expires.
func (s *Service) unreserve(ctx context.Context, id string) {
	if err := s.purge(context.WithoutCancel(ctx), `id = ? AND stored = 0`, id); err != nil {
		s.log.Warn("the space of a refused vault block is freed later", "error", err)
	}
}

// publish moves a staged block to the object store; the caller holds the content lock and owns the row.
func (s *Service) publish(ctx context.Context, id string, staged *storage.Staged, sum [sha256.Size]byte) error {
	if s.store.HasObject(id) {
		if same, err := s.store.Matches(id, 0, files.BlockSize, sum); err != nil || same {
			return err
		}
		// The row says that nothing was stored, so this is what an interrupted request left.
		var stored bool
		if err := s.db.Read().QueryRowContext(ctx, `SELECT stored FROM safe_blocks WHERE id = ?`, id).Scan(&stored); errors.Is(err, sql.ErrNoRows) {
			return errBlockNotFound
		} else if err != nil {
			return err
		}
		if stored {
			return files.ErrIDInUse
		}
		if err := s.store.Delete(id); err != nil {
			return err
		}
	}
	if err := errors.Join(s.store.Abort(id), s.store.Begin(id)); err != nil {
		return fmt.Errorf("create block directory: %w", err)
	}
	if err := errors.Join(staged.Publish(id, 0), s.store.Commit(id, []int64{files.BlockSize})); err != nil {
		return errors.Join(fmt.Errorf("publish block: %w", err), s.store.Abort(id))
	}
	return nil
}

// OpenBlock opens a stored block of the user's safe.
func (s *Service) OpenBlock(ctx context.Context, userID, safeID, id string) (*os.File, int64, error) {
	return files.OpenChunk(ctx, s.store, s.log, 0, func(ctx context.Context) (files.Content, error) {
		var found bool
		err := s.db.Read().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM safe_blocks b JOIN safes f ON f.id = b.safe_id
			WHERE b.id = ? AND b.safe_id = ? AND b.stored = 1 AND f.user_id = ? AND f.deleted = 0)`, id, safeID, userID).Scan(&found)
		if err != nil {
			return files.Content{}, err
		}
		if !found {
			return files.Content{}, errBlockNotFound
		}
		return files.Content{ID: id, Layout: files.BlockLayout}, nil
	})
}

// purge removes the matching blocks in batches, so that a large deletion does not block other writers.
func (s *Service) purge(ctx context.Context, condition string, arg any) error {
	for {
		ids, err := s.matching(ctx, condition, arg)
		if err != nil || len(ids) == 0 {
			return err
		}
		times, err := files.ReadObjectTimes(ctx, s.store, ids)
		if err != nil {
			return err
		}
		var gone []string
		if err := s.db.Write(ctx, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, `DELETE FROM safe_blocks WHERE `+condition+` AND id IN (SELECT value FROM json_each(?)) RETURNING id`, arg, jsonList(ids))
			if err != nil {
				return err
			}
			if gone, err = scanIDs(rows); err != nil {
				return err
			}
			return files.MarkReleased(ctx, tx, gone, times)
		}); err != nil {
			return err
		}
		files.Purge(ctx, s.db, s.store, s.log, gone)
		if len(ids) < purgeBatch || len(gone) == 0 {
			return nil
		}
	}
}

func (s *Service) matching(ctx context.Context, condition string, arg any) ([]string, error) {
	rows, err := s.db.Read().QueryContext(ctx, `SELECT id FROM safe_blocks WHERE `+condition+fmt.Sprintf(` LIMIT %d`, purgeBatch), arg)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

func scanIDs(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, errors.Join(rows.Err(), rows.Close())
}
