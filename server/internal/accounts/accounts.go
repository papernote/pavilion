// Package accounts deletes whole accounts, after a delay in which every administrator can cancel it.
package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/folders"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/safes"
	"pavilion/server/internal/storage"
	"pavilion/server/internal/uploads"
	"pavilion/server/internal/users"
)

const (
	delay = 14 * 24 * time.Hour
	// A deletion this late was missed while the server was off, or comes from a restored backup.
	missedAfter = 24 * time.Hour
	missedDelay = 3 * 24 * time.Hour

	// Both limits count per 24 hours; the second one stops an administrator who makes more administrators.
	maxPerAdmin  = 5
	maxPerServer = 10

	open = `cancelled_at IS NULL AND finished_at IS NULL`
)

type Service struct {
	db      *database.DB
	store   *storage.Store
	log     *slog.Logger
	folders *folders.Service
	uploads *uploads.Service
	safes   *safes.Service
}

func NewService(db *database.DB, store *storage.Store, settings *admin.SettingsStore, log *slog.Logger) *Service {
	return &Service{db, store, log, folders.NewService(db, store, log), uploads.NewService(db, store, settings, log), safes.NewService(db, store, log)}
}

// Loss is what a deletion destroys; files inside safes cannot be counted.
type Loss struct {
	Files     int64 `json:"files"`
	Folders   int64 `json:"folders"`
	Vaults    int64 `json:"vaults"`
	UsedBytes int64 `json:"used_bytes"`
}

func (s *Service) Loss(ctx context.Context, userID string) (l Loss, err error) {
	err = s.db.Bulk().QueryRowContext(ctx, `SELECT used_bytes,
		(SELECT count(*) FROM nodes WHERE user_id = u.id AND kind = 'file'), (SELECT count(*) FROM nodes WHERE user_id = u.id AND kind = 'folder'),
		(SELECT count(*) FROM safes WHERE user_id = u.id AND deleted = 0) FROM users u WHERE id = ?`, userID).
		Scan(&l.UsedBytes, &l.Files, &l.Folders, &l.Vaults)
	if errors.Is(err, sql.ErrNoRows) {
		err = files.Errorf(files.NotFound, "user not found")
	}
	return l, err
}

// Schedule must run in a transaction that has checked the administrator and their password.
func (s *Service) Schedule(ctx context.Context, tx *sql.Tx, actor files.Actor, userID, typedName string) error {
	if !actor.Admin {
		return identity.ErrNotAdmin
	}
	if userID == actor.UserID {
		return files.Errorf(files.Conflict, "you cannot delete your own account")
	}
	user, err := users.Get(ctx, tx, userID)
	if errors.Is(err, users.ErrNotFound) {
		return files.Errorf(files.NotFound, "user not found")
	}
	if err != nil {
		return err
	}
	switch {
	case users.NormalizeUsername(typedName) != user.Username:
		return files.Errorf(files.Invalid, "the username does not match")
	case user.Role != users.RoleUser:
		return files.Errorf(files.Conflict, "remove the administrator rights of this user first")
	case user.Deletion != nil:
		return files.Errorf(files.Conflict, "the deletion of this account is already scheduled")
	}
	now := time.Now()
	var own, all int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE scheduled_by = ?), count(*) FROM account_deletions WHERE scheduled_at > ?`,
		actor.UserID, now.Add(-24*time.Hour).UnixMilli()).Scan(&own, &all); err != nil {
		return err
	}
	if own >= maxPerAdmin || all >= maxPerServer {
		return files.Errorf(files.QuotaExceeded, "too many deletions were scheduled today")
	}
	due := now.Add(delay)
	if _, err := tx.ExecContext(ctx, `INSERT INTO account_deletions (user_id, username, scheduled_by, scheduled_by_name, scheduled_at, due_at)
		VALUES (?, ?, ?, ?, ?, ?)`, userID, user.Username, actor.UserID, actor.Username, now.UnixMilli(), due.UnixMilli()); err != nil {
		return err
	}
	return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "account_deletion_scheduled", IP: actor.IP,
		Detail: fmt.Sprintf("%s for %s", describe(user.Username, userID), due.UTC().Format(time.DateOnly))})
}

func describe(username, id string) string { return fmt.Sprintf("%s (user %s)", username, id) }

func (s *Service) Cancel(ctx context.Context, actor files.Actor, userID string) error {
	if !actor.Admin {
		return identity.ErrNotAdmin
	}
	return files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		found, err := cancel(ctx, tx, userID, actor, "")
		if err != nil || found {
			return err
		}
		var running bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM account_deletions WHERE user_id = ? AND `+open+`)`, userID).Scan(&running); err != nil {
			return err
		}
		if running {
			return files.Errorf(files.Conflict, "the account is already being deleted")
		}
		return files.Errorf(files.NotFound, "no deletion is scheduled for this user")
	})
}

func cancel(ctx context.Context, tx *sql.Tx, userID string, actor files.Actor, reason string) (found bool, err error) {
	var username string
	err = tx.QueryRowContext(ctx, `UPDATE account_deletions SET cancelled_at = ? WHERE user_id = ? AND started_at IS NULL AND `+open+` RETURNING username`,
		time.Now().UnixMilli(), userID).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "account_deletion_cancelled", IP: actor.IP, Detail: describe(username, userID) + reason})
}
