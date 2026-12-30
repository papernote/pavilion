package admin

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"pavilion/server/internal/database"
)

const (
	usageQueue     = 4096
	usageFlush     = time.Second
	usageMaxRows   = 200_000
	usageDays      = 30
	usageRecent    = 100
	lastUsedEvery  = 5 * time.Minute
	finalFlushTime = 5 * time.Second
)

// APIRequest is one external API call; TokenID is only set for a verified token.
type APIRequest struct {
	At       int64
	TokenID  string
	UserID   string
	DeviceID string
	Method   string
	Route    string
	Status   int
	IP       string
}

// Usage queues requests in memory so that a slow disk never delays a response.
type Usage struct {
	db      *database.DB
	log     *slog.Logger
	queue   chan APIRequest
	wake    chan struct{}
	dropped atomic.Int64
	maxRows int64
	// untrimmed counts the rows added since the last trim.
	untrimmed int64
}

func NewUsage(db *database.DB, log *slog.Logger) *Usage {
	return &Usage{db: db, log: log, queue: make(chan APIRequest, usageQueue), wake: make(chan struct{}, 1), maxRows: usageMaxRows}
}

// Record never blocks; when the queue is full the request is counted as dropped and logged later.
func (u *Usage) Record(r APIRequest) {
	select {
	case u.queue <- r:
	default:
		u.dropped.Add(1)
	}
	if len(u.queue) >= cap(u.queue)/2 {
		select {
		case u.wake <- struct{}{}:
		default:
		}
	}
}

// Run stores queued requests until ctx ends, then stores the rest.
func (u *Usage) Run(ctx context.Context) {
	tick := time.NewTicker(usageFlush)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-tick.C:
		case <-u.wake:
		}
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finalFlushTime)
		if err := u.Flush(flushCtx); err != nil {
			u.log.Error("API usage not stored", "error", err)
		}
		cancel()
		if ctx.Err() != nil {
			return
		}
	}
}

// Flush stores what is queued now and trims the table once enough was added; only one may run at a time.
func (u *Usage) Flush(ctx context.Context) error {
	if n := u.dropped.Swap(0); n > 0 {
		u.log.Warn("API usage records dropped", "count", n)
	}
	var batch []APIRequest
	for len(batch) < cap(u.queue) {
		select {
		case r := <-u.queue:
			batch = append(batch, r)
			continue
		default:
		}
		break
	}
	if len(batch) == 0 {
		return nil
	}
	return u.db.Write(ctx, func(tx *sql.Tx) error {
		insert, err := tx.PrepareContext(ctx, `INSERT INTO api_requests (at, token_id, user_id, method, route, status, ip)
			VALUES (?, nullif(?, ''), nullif(?, ''), ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer insert.Close()
		used := map[string]APIRequest{}
		for _, r := range batch {
			if _, err := insert.ExecContext(ctx, r.At, r.TokenID, r.UserID, r.Method, r.Route, r.Status, r.IP); err != nil {
				return err
			}
			if r.TokenID != "" {
				used[r.TokenID] = r
			}
		}
		for _, r := range used {
			if err := touch(ctx, tx, r); err != nil {
				return err
			}
		}
		u.untrimmed += int64(len(batch))
		if u.untrimmed < u.maxRows/100 {
			return nil
		}
		u.untrimmed = 0
		return u.trim(ctx, tx)
	})
}

// trim limits requests without a valid token apart from the others, so that a flood of them cannot erase the use of tokens.
func (u *Usage) trim(ctx context.Context, tx *sql.Tx) error {
	const query = `DELETE FROM api_requests WHERE token_id IS %[1]s AND id <= (
		SELECT id FROM api_requests WHERE token_id IS %[1]s ORDER BY id DESC LIMIT 1 OFFSET ?)`
	return execAll(ctx, tx,
		statement{fmt.Sprintf(query, "NOT NULL"), u.maxRows},
		statement{fmt.Sprintf(query, "NULL"), u.maxRows / 10},
	)
}

func touch(ctx context.Context, tx *sql.Tx, r APIRequest) error {
	before := r.At - lastUsedEvery.Milliseconds()
	if _, err := tx.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at <= ?)`,
		r.At, r.TokenID, before); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, last_ip = ? WHERE id = ? AND last_seen_at <= ?`,
		r.At, r.IP, r.DeviceID, before)
	return err
}

type UsageDay struct {
	Day      string `json:"day"`
	Requests int64  `json:"requests"`
	Denied   int64  `json:"denied"`
}

type UsageEntry struct {
	At       int64   `json:"at"`
	TokenID  *string `json:"token_id"`
	Username *string `json:"username"`
	Method   string  `json:"method"`
	Route    string  `json:"route"`
	Status   int     `json:"status"`
	IP       string  `json:"ip"`
}

type UsageSummary struct {
	Days   []UsageDay   `json:"days"`
	Recent []UsageEntry `json:"recent"`
}

// Days counts requests per UTC day, newest first; an empty userID counts everyone's.
func (u *Usage) Days(ctx context.Context, userID string) ([]UsageDay, error) {
	since := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-usageDays).UnixMilli()
	rows, err := u.db.Read().QueryContext(ctx, `SELECT strftime('%Y-%m-%d', at / 1000, 'unixepoch') AS day, count(*), sum(status IN (401, 403, 429))
		FROM api_requests WHERE at >= ?1 AND (?2 = '' OR user_id = ?2) GROUP BY day ORDER BY day DESC`, since, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UsageDay{}
	for rows.Next() {
		var d UsageDay
		if err := rows.Scan(&d.Day, &d.Requests, &d.Denied); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Summary counts requests per UTC day, newest first, and lists the latest ones.
func (u *Usage) Summary(ctx context.Context) (UsageSummary, error) {
	out := UsageSummary{Days: []UsageDay{}, Recent: []UsageEntry{}}
	var err error
	if out.Days, err = u.Days(ctx, ""); err != nil {
		return out, err
	}
	recent, err := u.db.Read().QueryContext(ctx, `SELECT r.at, r.token_id, u.username, r.method, r.route, r.status, r.ip
		FROM api_requests r LEFT JOIN users u ON u.id = r.user_id ORDER BY r.id DESC LIMIT ?`, usageRecent)
	if err != nil {
		return out, err
	}
	defer recent.Close()
	for recent.Next() {
		var e UsageEntry
		if err := recent.Scan(&e.At, &e.TokenID, &e.Username, &e.Method, &e.Route, &e.Status, &e.IP); err != nil {
			return out, err
		}
		out.Recent = append(out.Recent, e)
	}
	return out, recent.Err()
}
