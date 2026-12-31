package folders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
)

const dayMillis = int64(24 * time.Hour / time.Millisecond)

var (
	// The schema of users.trash_days allows the same values; 0 keeps the trash forever.
	trashDays = []int64{0, 1, 7, 30, 90}

	errTrashDays = files.Errorf(files.Invalid, "days must be 0, 1, 7, 30 or 90")
	errKept      = errors.New("the user keeps the trash longer now")
)

func expiredBefore(days int64) int64 { return time.Now().UnixMilli() - days*dayMillis }

// CountExpired counts what cleaning up after this many days would delete now, including everything inside folders.
func (s *Service) CountExpired(ctx context.Context, userID string, days int64) (int64, error) {
	if !slices.Contains(trashDays, days) {
		return 0, errTrashDays
	}
	if days == 0 {
		return 0, nil
	}
	return countExpired(ctx, s.db.Bulk(), userID, days)
}

func countExpired(ctx context.Context, q files.Querier, userID string, days int64) (n int64, err error) {
	err = q.QueryRowContext(ctx, `WITH RECURSIVE doomed(id) AS (
		SELECT id FROM nodes WHERE user_id = ?1 AND trashed_at <= ?2
		UNION
		SELECT n.id FROM doomed CROSS JOIN nodes n ON n.user_id = ?1 AND n.parent_id = doomed.id
	) SELECT count(*) FROM doomed`, userID, expiredBefore(days)).Scan(&n)
	return n, err
}

// SetTrashDays refuses a shorter time that would delete more items than the user has confirmed.
func (s *Service) SetTrashDays(ctx context.Context, actor files.Actor, days, confirmed int64) error {
	if !slices.Contains(trashDays, days) {
		return errTrashDays
	}
	return files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		var current int64
		if err := tx.QueryRowContext(ctx, `SELECT trash_days FROM users WHERE id = ?`, actor.UserID).Scan(&current); err != nil {
			return err
		}
		if current == days {
			return nil
		}
		if days == 0 {
			settings, err := admin.NewSettingsStore(s.db).GetTx(ctx, tx)
			if err != nil {
				return err
			}
			if !settings.TrashNeverAllowed {
				return files.Errorf(files.Invalid, "the administrator requires the trash to be emptied")
			}
		} else if current == 0 || days < current {
			if n, err := countExpired(ctx, tx, actor.UserID, days); err != nil {
				return err
			} else if n > confirmed {
				return files.Errorf(files.Conflict, "this would delete more items than were confirmed")
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET trash_days = ? WHERE id = ?`, days, actor.UserID); err != nil {
			return err
		}
		detail := fmt.Sprintf("%d days", days)
		if days == 0 {
			detail = "never"
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "trash_days_changed", IP: actor.IP, Detail: detail})
	})
}

// ExpireTrash deletes what was in the trash for longer than its owner wants; run it periodically.
func (s *Service) ExpireTrash(ctx context.Context) error {
	owners, err := s.expiredOwners(ctx)
	if err != nil {
		return err
	}
	var failed error
	for user, days := range owners {
		actor := files.Actor{Principal: identity.Principal{UserID: user}}
		err := s.purge(ctx, actor, "trash_expired", "trash", target{user, `trashed_at <= ?2`, expiredBefore(days)}, func(tx *sql.Tx) error {
			var unchanged bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = ? AND disabled = 0 AND trash_days BETWEEN 1 AND ?)`, user, days).Scan(&unchanged)
			if err == nil && !unchanged {
				return errKept
			}
			return err
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && !errors.Is(err, errKept) {
			failed = errors.Join(failed, fmt.Errorf("trash of user %s: %w", user, err))
		}
	}
	return failed
}

// Disabled users are left out, because they cannot restore anything.
func (s *Service) expiredOwners(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.Read().QueryContext(ctx, `SELECT id, trash_days FROM users u WHERE disabled = 0 AND trash_days > 0
		AND EXISTS (SELECT 1 FROM nodes n WHERE n.user_id = u.id AND n.trashed_at <= ?1 - u.trash_days * ?2)`, time.Now().UnixMilli(), dayMillis)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var days int64
		if err := rows.Scan(&id, &days); err != nil {
			return nil, err
		}
		out[id] = days
	}
	return out, rows.Err()
}
