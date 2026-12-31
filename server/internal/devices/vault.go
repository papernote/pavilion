package devices

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"

	"pavilion/server/internal/database"
	"pavilion/server/internal/users"
)

// SafeHeader is the part of a safe that is sealed under the vault key.
type SafeHeader struct {
	ID     string
	Header []byte
}

// SafeReplacement is a re-sealed header with the SHA-256 of the one it replaces.
type SafeReplacement struct {
	ID           string
	PreviousHash []byte
	Header       []byte
}

// VaultKeys reads safe headers and the lists of share and node keys in one snapshot; envelopes are valid only during the call.
func VaultKeys(ctx context.Context, db *database.DB, userID string, begin func(version int64, safes []SafeHeader) error, list func(name string) error, each func(id string, envelope []byte) error) error {
	tx, err := db.Bulk().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int64
	if err := tx.QueryRowContext(ctx, `SELECT vault_version FROM users WHERE id = ?`, userID).Scan(&version); err != nil {
		return err
	}
	safes, err := safeHeaders(ctx, tx, userID)
	if err != nil {
		return err
	}
	if err := begin(version, safes); err != nil {
		return err
	}
	if err := list("shares"); err != nil {
		return err
	}
	if err := eachKey(ctx, tx, `SELECT id, owner_envelope FROM shares WHERE owner_id = ? AND owner_envelope IS NOT NULL`, userID, each); err != nil {
		return err
	}
	if err := list("nodes"); err != nil {
		return err
	}
	return eachKey(ctx, tx, `SELECT id, key_envelope FROM nodes WHERE user_id = ?`, userID, each)
}

func eachKey(ctx context.Context, tx *sql.Tx, query, userID string, each func(id string, envelope []byte) error) error {
	rows, err := tx.QueryContext(ctx, query, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var envelope sql.RawBytes
		if err := rows.Scan(&id, &envelope); err != nil {
			return err
		}
		if err := each(id, envelope); err != nil {
			return err
		}
	}
	return rows.Err()
}

func safeHeaders(ctx context.Context, tx *sql.Tx, userID string) ([]SafeHeader, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, header FROM safes WHERE user_id = ? AND deleted = 0`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SafeHeader
	for rows.Next() {
		var h SafeHeader
		if err := rows.Scan(&h.ID, &h.Header); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// replaceSafeHeaders fails when a header changed since the client read it, so no old password returns.
func replaceSafeHeaders(ctx context.Context, tx *sql.Tx, userID string, headers []SafeReplacement) error {
	current, err := safeHeaders(ctx, tx, userID)
	if err != nil {
		return err
	}
	hashes := make(map[string][sha256.Size]byte, len(current))
	for _, h := range current {
		hashes[h.ID] = sha256.Sum256(h.Header)
	}
	for _, h := range headers {
		hash, ok := hashes[h.ID]
		if !ok || !bytes.Equal(hash[:], h.PreviousHash) {
			return ErrNodesChanged
		}
		delete(hashes, h.ID)
		if _, err := tx.ExecContext(ctx, `UPDATE safes SET header = ? WHERE id = ?`, h.Header, h.ID); err != nil {
			return err
		}
	}
	if len(hashes) != 0 {
		return ErrNodesChanged
	}
	return nil
}

func CountNodes(ctx context.Context, q users.Querier, userID string) (n int, err error) {
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

// CountShareKeys counts the shares whose key the owner keeps, because they take new items.
func CountShareKeys(ctx context.Context, q users.Querier, userID string) (n int, err error) {
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM shares WHERE owner_id = ? AND owner_envelope IS NOT NULL`, userID).Scan(&n)
	return n, err
}

type Rotation struct {
	UserID         string
	DeviceID       string
	SessionID      string
	FromVersion    int64
	Nodes          *NodeKeys // without repeated IDs, like Shares
	Shares         *NodeKeys
	Safes          []SafeReplacement
	DeviceEnvelope []byte
	Password       users.Password
	Recovery       users.Recovery
	AccountPrivate []byte
	IP             string
}

func replaceKeys(ctx context.Context, tx *sql.Tx, query, userID string, keys *NodeKeys) error {
	update, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer update.Close()
	return keys.each(func(id string, envelope []byte) error {
		res, err := update.ExecContext(ctx, envelope, id, userID)
		if err != nil {
			return err
		}
		if changed, err := res.RowsAffected(); err != nil || changed == 1 {
			return err
		}
		return ErrNodesChanged
	})
}

// Rotate re-seals all vault-keyed data and ends other devices, sessions and API tokens.
func Rotate(ctx context.Context, tx *sql.Tx, r Rotation) error {
	if err := users.CheckVersion(ctx, tx, r.UserID, r.FromVersion); err != nil {
		return err
	}
	nodes, err := CountNodes(ctx, tx, r.UserID)
	if err != nil {
		return err
	}
	shares, err := CountShareKeys(ctx, tx, r.UserID)
	if err != nil {
		return err
	}
	if nodes != r.Nodes.Len() || shares != r.Shares.Len() {
		return ErrNodesChanged
	}
	if err := replaceKeys(ctx, tx, `UPDATE nodes SET key_envelope = ? WHERE id = ? AND user_id = ?`, r.UserID, r.Nodes); err != nil {
		return err
	}
	if err := replaceKeys(ctx, tx, `UPDATE shares SET owner_envelope = ? WHERE id = ? AND owner_id = ? AND owner_envelope IS NOT NULL`, r.UserID, r.Shares); err != nil {
		return err
	}
	if err := replaceSafeHeaders(ctx, tx, r.UserID, r.Safes); err != nil {
		return err
	}
	if err := users.SetPassword(ctx, tx, r.UserID, r.Password); err != nil {
		return err
	}
	if err := users.SetRecovery(ctx, tx, r.UserID, r.Recovery); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET vault_version = vault_version + 1, account_private_envelope = ? WHERE id = ?`,
		r.AccountPrivate, r.UserID); err != nil {
		return err
	}
	// Foreign keys end the sessions and tokens of removed devices, not tokens without a device.
	if _, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE user_id = ? AND id <> ?`, r.UserID, r.DeviceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id <> ?`, r.UserID, r.SessionID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE user_id = ? AND device_id IS NULL`, r.UserID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET envelope = ? WHERE id = ?`, r.DeviceEnvelope, r.DeviceID); err != nil {
		return err
	}
	return record(ctx, tx, r.UserID, "vault_rotated", r.IP, "")
}
