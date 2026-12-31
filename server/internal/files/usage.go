package files

import (
	"context"
	"database/sql"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/users"
)

const (
	// Also hard-coded in the triggers that maintain users.used_bytes.
	NodeOverhead      = 1024
	ContentOverhead   = 4096
	ShareItemOverhead = 128

	// MaxNodes keeps a vault rotation, which sends one envelope per node, below its body limit.
	MaxNodes = 1_000_000
)

// Write is db.Write that first re-checks the caller's session and rights.
func Write(ctx context.Context, db *database.DB, p identity.Principal, fn func(tx *sql.Tx) error) error {
	return db.Write(ctx, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, p); err != nil {
			return err
		}
		return fn(tx)
	})
}

func CheckQuota(ctx context.Context, tx *sql.Tx, userID string, bytes, nodes int64) error {
	var quota, used, count int64
	if err := tx.QueryRowContext(ctx, `SELECT quota_bytes, used_bytes, node_count FROM users WHERE id = ?`, userID).Scan(&quota, &used, &count); err != nil {
		return err
	}
	if nodes > 0 && count+nodes > MaxNodes {
		return Errorf(QuotaExceeded, "an account can hold at most 1000000 files and folders")
	}
	if quota > 0 && bytes > 0 && bytes > quota-used {
		discount, err := users.TrashDiscount(ctx, tx, userID)
		if err != nil {
			return err
		}
		if bytes > quota-used+discount {
			return errNoSpace
		}
	}
	return nil
}

var errNoSpace = Errorf(QuotaExceeded, "not enough storage space left")

// CheckRestore refuses a restore that lowered the trash discount so far that the account is over its quota.
func CheckRestore(ctx context.Context, tx *sql.Tx, userID string, before int64) error {
	var quota, used int64
	if err := tx.QueryRowContext(ctx, `SELECT quota_bytes, used_bytes FROM users WHERE id = ?`, userID).Scan(&quota, &used); err != nil {
		return err
	}
	after, err := users.TrashDiscount(ctx, tx, userID)
	if err != nil {
		return err
	}
	if quota > 0 && after < before && used-after > quota {
		return errNoSpace
	}
	return nil
}

func NodeSize(envelopes ...[]byte) int64 {
	n := int64(NodeOverhead)
	for _, e := range envelopes {
		n += int64(len(e))
	}
	return n
}

// Count pairs stored counters with values recomputed from the rows.
type Count struct {
	Username    string
	UsedBytes   int64
	Nodes       int64
	ActualBytes int64
	ActualNodes int64
}

func (c Count) Correct() bool { return c.UsedBytes == c.ActualBytes && c.Nodes == c.ActualNodes }

// Recount computes the counters of all users from the rows they stand for.
func Recount(ctx context.Context, q Querier) ([]Count, error) {
	rows, err := q.QueryContext(ctx, `SELECT u.username, u.used_bytes, u.node_count,
		(SELECT coalesce(sum(?1 + length(key_envelope) + length(meta_envelope) + coalesce(length(content_key_envelope), 0)
			+ coalesce(length(manifest_envelope), 0)), 0) FROM nodes WHERE user_id = u.id)
		+ (SELECT coalesce(sum(?1 + length(envelope)), 0) FROM shares WHERE owner_id = u.id)
		+ (SELECT coalesce(sum(?3 + length(key_envelope)), 0) FROM share_items WHERE owner_id = u.id)
		+ (SELECT coalesce(sum(?2 + encrypted_size), 0) FROM contents WHERE user_id = u.id)
		+ (SELECT coalesce(sum(?2 + encrypted_size), 0) FROM uploads WHERE user_id = u.id)
		+ (SELECT coalesce(sum(?1 + length(header) + length(index_envelope)), 0) FROM safes WHERE user_id = u.id)
		+ (SELECT count(*) * (?2 + ?4) FROM safe_blocks WHERE user_id = u.id),
		(SELECT count(*) FROM nodes WHERE user_id = u.id) FROM users u ORDER BY u.username`, NodeOverhead, ContentOverhead, ShareItemOverhead, BlockSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Count
	for rows.Next() {
		var c Count
		if err := rows.Scan(&c.Username, &c.UsedBytes, &c.Nodes, &c.ActualBytes, &c.ActualNodes); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
