package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/files"
	"pavilion/server/internal/users"
)

const (
	// A share can hold 2000 items, so few of them fill a transaction.
	shareBatch   = 20
	contentBatch = 1000
)

// RunDue deletes the accounts whose time has come and finishes interrupted deletions; run it periodically.
func (s *Service) RunDue(ctx context.Context) error {
	if err := s.postponeMissed(ctx); err != nil {
		return err
	}
	ids, err := s.queryIDs(ctx, `SELECT user_id FROM account_deletions WHERE `+open+` AND (started_at IS NOT NULL OR due_at <= ?) ORDER BY due_at, id`,
		time.Now().UnixMilli())
	if err != nil {
		return err
	}
	var failed error
	for _, id := range ids {
		if err := s.run(ctx, id); ctx.Err() != nil {
			return ctx.Err()
		} else if err != nil {
			failed = errors.Join(failed, fmt.Errorf("delete user %s: %w", id, err))
		}
	}
	return failed
}

func (s *Service) queryIDs(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.Read().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// postponeMissed gives administrators time to cancel, because a restored backup may hold the deletion they want to undo.
func (s *Service) postponeMissed(ctx context.Context) error {
	now := time.Now()
	missed, err := s.queryIDs(ctx, `SELECT user_id FROM account_deletions WHERE `+open+` AND started_at IS NULL AND due_at < ?`, now.Add(-missedAfter).UnixMilli())
	if err != nil {
		return err
	}
	for _, id := range missed {
		due := now.Add(missedDelay)
		if err := s.db.Write(ctx, func(tx *sql.Tx) error {
			var username string
			err := tx.QueryRowContext(ctx, `UPDATE account_deletions SET due_at = ? WHERE user_id = ? AND started_at IS NULL AND `+open+` RETURNING username`,
				due.UnixMilli(), id).Scan(&username)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return admin.RecordTx(ctx, tx, admin.Event{Type: "account_deletion_postponed", Detail: fmt.Sprintf("%s to %s", describe(username, id), due.UTC().Format(time.DateOnly))})
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) run(ctx context.Context, userID string) error {
	if started, err := s.start(ctx, userID); err != nil || !started {
		return err
	}
	for {
		// Limited, because each share takes its items along.
		n, err := s.exec(ctx, `DELETE FROM shares WHERE id IN (SELECT id FROM shares WHERE owner_id = ?1 OR recipient_id = ?1 LIMIT ?2)`, userID, shareBatch)
		if err != nil {
			return err
		}
		if n == 0 {
			break
		}
	}
	if err := s.folders.DeleteAll(ctx, userID); err != nil {
		return err
	}
	if err := s.uploads.DiscardAll(ctx, userID); err != nil {
		return err
	}
	if err := s.safes.DeleteAll(ctx, userID); err != nil {
		return err
	}
	if err := s.releaseContents(ctx, userID); err != nil {
		return err
	}
	return s.finish(ctx, userID)
}

func (s *Service) exec(ctx context.Context, query string, args ...any) (n int64, err error) {
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// start signs the user out for good, so that nothing new can appear while the rest is deleted.
func (s *Service) start(ctx context.Context, userID string) (started bool, err error) {
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		var before sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT started_at FROM account_deletions WHERE user_id = ? AND `+open+` AND (started_at IS NOT NULL OR due_at <= ?)`,
			userID, time.Now().UnixMilli()).Scan(&before)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		user, err := users.Get(ctx, tx, userID)
		if err != nil {
			return err
		}
		if user.Role != users.RoleUser {
			_, err := cancel(ctx, tx, userID, files.Actor{}, ", who is an administrator")
			return err
		}
		started = true
		if before.Valid {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE account_deletions SET started_at = ? WHERE user_id = ? AND `+open, time.Now().UnixMilli(), userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET disabled = 1 WHERE id = ?`, userID); err != nil {
			return err
		}
		return deleteRows(ctx, tx, userID, "sessions", "api_tokens", "passkeys", "recovery_tokens", "devices")
	})
	return started, err
}

func deleteRows(ctx context.Context, tx *sql.Tx, userID string, tables ...string) error {
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id = ?`, userID); err != nil {
			return err
		}
	}
	return nil
}

// releaseContents removes contents without a node, which nothing else would find.
func (s *Service) releaseContents(ctx context.Context, userID string) error {
	for {
		ids, err := s.queryIDs(ctx, `SELECT id FROM contents WHERE user_id = ? LIMIT ?`, userID, contentBatch)
		if err != nil || len(ids) == 0 {
			return err
		}
		times, err := files.ReadObjectTimes(ctx, s.store, ids)
		if err != nil {
			return err
		}
		var released []string
		if err := s.db.Write(ctx, func(tx *sql.Tx) (err error) {
			released, err = files.ReleaseContents(ctx, tx, userID, ids, times)
			return err
		}); err != nil {
			return err
		}
		if len(released) == 0 {
			return errors.New("some contents are still in use")
		}
		files.Purge(ctx, s.db, s.store, s.log, released)
	}
}

// finish fails on a foreign key if anything of the user is left, and the next run tries again.
func (s *Service) finish(ctx context.Context, userID string) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := deleteRows(ctx, tx, userID, "api_requests"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM invites WHERE created_by = ?1 OR used_by = ?1`, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
			return err
		}
		var username, by string
		if err := tx.QueryRowContext(ctx, `UPDATE account_deletions SET finished_at = ? WHERE user_id = ? AND `+open+` RETURNING username, scheduled_by_name`,
			time.Now().UnixMilli(), userID).Scan(&username, &by); err != nil {
			return err
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: userID, Type: "account_deleted", Detail: describe(username, userID) + ", scheduled by " + by})
	})
}
