package admin

import (
	"context"
	"database/sql"
	"time"

	"pavilion/server/internal/database"
)

const (
	day            = 24 * time.Hour
	usageRetention = 90 * day
	eventRetention = 365 * day
	expiredKept    = 30 * day

	eventsPerUser = 5_000
	eventsShared  = 100_000
)

// Event kinds are counted apart, so no kind pushes out another.
const (
	eventKind = `CASE WHEN type IN ('login_failed', 'totp_failed', 'recovery_failed', 'passkey_failed', 'credential_check_failed') THEN 1
		WHEN type IN ('node_deleted', 'trash_emptied', 'trash_expired', 'share_created', 'share_revoked', 'share_removed', 'share_updates_stopped') THEN 2 ELSE 0 END`

	trimPerUser = `DELETE FROM events WHERE id IN (SELECT id FROM (
		SELECT id, row_number() OVER (PARTITION BY ` + eventKind + `, user_id ORDER BY id DESC) AS place FROM events) WHERE place > ?)`
	trimShared = `DELETE FROM events WHERE id IN (SELECT id FROM (
		SELECT id, row_number() OVER (PARTITION BY ` + eventKind + ` ORDER BY id DESC) AS place FROM events
		WHERE user_id IN (SELECT id FROM users WHERE role = 'user')) WHERE place > ?)`
)

func CleanCredentials(ctx context.Context, db *database.DB) error {
	old := time.Now().Add(-expiredKept).UnixMilli()
	return db.Write(ctx, func(tx *sql.Tx) error {
		return execAll(ctx, tx,
			// Deleting a device also deletes its token through the foreign key.
			statement{`DELETE FROM devices WHERE id IN (SELECT device_id FROM api_tokens WHERE expires_at <= ?)`, old},
			statement{`DELETE FROM api_tokens WHERE expires_at <= ?`, old},
			statement{`DELETE FROM invites WHERE used_by IS NULL AND expires_at <= ?`, old},
		)
	})
}

// TrimHistory limits deleted accounts, events and API requests by age, and events by count.
func TrimHistory(ctx context.Context, db *database.DB) error {
	return trimHistory(ctx, db, eventsPerUser, eventsShared)
}

func trimHistory(ctx context.Context, db *database.DB, perUser, shared int64) error {
	now := time.Now()
	return db.Write(ctx, func(tx *sql.Tx) error {
		return execAll(ctx, tx,
			statement{`DELETE FROM api_requests WHERE at < ?`, now.Add(-usageRetention).UnixMilli()},
			statement{`DELETE FROM events WHERE at < ?`, now.Add(-eventRetention).UnixMilli()},
			statement{`DELETE FROM account_deletions WHERE coalesce(cancelled_at, finished_at) < ?`, now.Add(-eventRetention).UnixMilli()},
			statement{trimPerUser, perUser},
			statement{trimShared, shared},
		)
	})
}

type statement struct {
	query string
	arg   int64
}

func execAll(ctx context.Context, tx *sql.Tx, list ...statement) error {
	for _, s := range list {
		if _, err := tx.ExecContext(ctx, s.query, s.arg); err != nil {
			return err
		}
	}
	return nil
}
