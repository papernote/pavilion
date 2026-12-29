package admin

import (
	"context"

	"pavilion/server/internal/database"
)

// Account is what an administrator may see of a user.
type Account struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	QuotaBytes  int64  `json:"quota_bytes"`
	UsedBytes   int64  `json:"used_bytes"`
	Disabled    bool   `json:"disabled"`
	CreatedAt   int64  `json:"created_at"`
	LastLoginAt *int64 `json:"last_login_at"`
}

// Accounts returns every user, or only the one with the given ID.
func Accounts(ctx context.Context, db *database.DB, id string) ([]Account, error) {
	rows, err := db.Read().QueryContext(ctx, `SELECT id, username, role, quota_bytes, used_bytes, disabled, created_at, last_login_at
		FROM users WHERE ?1 = '' OR id = ?1 ORDER BY username`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.Username, &a.Role, &a.QuotaBytes, &a.UsedBytes, &a.Disabled, &a.CreatedAt, &a.LastLoginAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Counts holds the totals of the status page.
type Counts struct {
	Users       int64
	Nodes       int64
	StoredBytes int64
}

func Count(ctx context.Context, db *database.DB) (c Counts, err error) {
	err = db.Read().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM nodes),
		(SELECT coalesce(sum(encrypted_size), 0) FROM contents)`).Scan(&c.Users, &c.Nodes, &c.StoredBytes)
	return c, err
}
