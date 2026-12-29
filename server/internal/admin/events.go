package admin

import (
	"context"
	"database/sql"
	"time"

	"pavilion/server/internal/database"
)

// Event is a security-relevant action; Detail must never contain secrets.
type Event struct {
	UserID string
	Type   string
	IP     string
	Detail string
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// RecordTx stores the event together with the change it describes.
func RecordTx(ctx context.Context, tx *sql.Tx, e Event) error {
	return record(ctx, tx, e)
}

// Record stores an event that belongs to no other change, such as a failed login.
func Record(ctx context.Context, db *database.DB, e Event) error {
	return db.Write(ctx, func(tx *sql.Tx) error { return record(ctx, tx, e) })
}

func record(ctx context.Context, x execer, e Event) error {
	user := sql.NullString{String: e.UserID, Valid: e.UserID != ""}
	_, err := x.ExecContext(ctx, `INSERT INTO events (at, user_id, type, ip, detail) VALUES (?, ?, ?, ?, ?)`,
		time.Now().UnixMilli(), user, e.Type, e.IP, e.Detail)
	return err
}

// EventEntry is a stored event as clients see it.
type EventEntry struct {
	ID       int64   `json:"id"`
	At       int64   `json:"at"`
	UserID   *string `json:"user_id"`
	Username *string `json:"username"`
	Type     string  `json:"type"`
	IP       string  `json:"ip"`
	Detail   string  `json:"detail"`
}

// Events returns the newest events with an ID below before (0 for all), of one user or, with an empty userID, of everyone.
func Events(ctx context.Context, db *database.DB, userID string, before int64, limit int) ([]EventEntry, error) {
	query := `SELECT e.id, e.at, e.user_id, u.username, e.type, e.ip, e.detail
		FROM events e LEFT JOIN users u ON u.id = e.user_id WHERE (? = 0 OR e.id < ?)`
	args := []any{before, before}
	if userID != "" {
		query += ` AND e.user_id = ?`
		args = append(args, userID)
	}
	rows, err := db.Read().QueryContext(ctx, query+` ORDER BY e.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventEntry{}
	for rows.Next() {
		var e EventEntry
		if err := rows.Scan(&e.ID, &e.At, &e.UserID, &e.Username, &e.Type, &e.IP, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
