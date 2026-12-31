package admin

import (
	"context"
	"database/sql"

	"pavilion/server/internal/database"
	"pavilion/server/internal/users"
)

type Account struct {
	ID          string          `json:"id"`
	Username    string          `json:"username"`
	Role        string          `json:"role"`
	QuotaBytes  int64           `json:"quota_bytes"`
	UsedBytes   int64           `json:"used_bytes"`
	Disabled    bool            `json:"disabled"`
	CreatedAt   int64           `json:"created_at"`
	LastLoginAt *int64          `json:"last_login_at"`
	Deletion    *users.Deletion `json:"deletion"`
}

// Accounts returns every user, or only the one with the given ID.
func Accounts(ctx context.Context, db *database.DB, id string) ([]Account, error) {
	rows, err := db.Read().QueryContext(ctx, `SELECT u.id, u.username, u.role, u.quota_bytes, u.used_bytes, u.disabled, u.created_at, u.last_login_at,
		d.scheduled_by_name, d.scheduled_at, d.due_at FROM users u
		LEFT JOIN account_deletions d ON d.user_id = u.id AND d.cancelled_at IS NULL AND d.finished_at IS NULL
		WHERE ?1 = '' OR u.id = ?1 ORDER BY u.username`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		var a Account
		var by sql.NullString
		var scheduled, due sql.NullInt64
		if err := rows.Scan(&a.ID, &a.Username, &a.Role, &a.QuotaBytes, &a.UsedBytes, &a.Disabled, &a.CreatedAt, &a.LastLoginAt, &by, &scheduled, &due); err != nil {
			return nil, err
		}
		if due.Valid {
			a.Deletion = &users.Deletion{ScheduledBy: by.String, ScheduledAt: scheduled.Int64, DueAt: due.Int64}
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		discount, err := users.TrashDiscount(ctx, db.Read(), out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].UsedBytes -= discount
	}
	return out, nil
}

type Counts struct {
	Users       int64
	Nodes       int64
	StoredBytes int64
	Deletions   int64
}

func Count(ctx context.Context, db *database.DB) (c Counts, err error) {
	err = db.Read().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM nodes),
		(SELECT coalesce(sum(encrypted_size), 0) FROM contents),
		(SELECT count(*) FROM account_deletions WHERE cancelled_at IS NULL AND finished_at IS NULL)`).Scan(&c.Users, &c.Nodes, &c.StoredBytes, &c.Deletions)
	return c, err
}
