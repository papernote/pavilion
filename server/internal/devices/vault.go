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

// SafeReplacement is a header sealed again, with the SHA-256 of the one that it was made from.
type SafeReplacement struct {
	ID           string
	PreviousHash []byte
	Header       []byte
}

// VaultKeys passes the vault version with the headers of all safes, and then every node key of one consistent snapshot; an envelope is only valid during its call.
func VaultKeys(ctx context.Context, db *database.DB, userID string, begin func(version int64, safes []SafeHeader) error, each func(id string, envelope []byte) error) error {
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
	// Unordered, because sorting every envelope would fill the space for temporary files.
	rows, err := tx.QueryContext(ctx, `SELECT id, key_envelope FROM nodes WHERE user_id = ?`, userID)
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

// replaceSafeHeaders fails when a header changed since the client read it, so that no old password comes back.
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

// CountNodes returns how many node keys a rotation must replace.
func CountNodes(ctx context.Context, q users.Querier, userID string) (n int, err error) {
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM nodes WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

type Rotation struct {
	UserID         string
	DeviceID       string
	SessionID      string
	FromVersion    int64
	Nodes          *NodeKeys // without repeated IDs
	Safes          []SafeReplacement
	DeviceEnvelope []byte
	Password       users.Password
	Recovery       users.Recovery
	AccountPrivate []byte
	IP             string
}

// Rotate replaces everything sealed under the vault key and removes every device, session and API token but the calling ones.
func Rotate(ctx context.Context, tx *sql.Tx, r Rotation) error {
	if err := users.CheckVersion(ctx, tx, r.UserID, r.FromVersion); err != nil {
		return err
	}
	count, err := CountNodes(ctx, tx, r.UserID)
	if err != nil {
		return err
	}
	if count != r.Nodes.Len() {
		return ErrNodesChanged
	}
	update, err := tx.PrepareContext(ctx, `UPDATE nodes SET key_envelope = ? WHERE id = ? AND user_id = ?`)
	if err != nil {
		return err
	}
	defer update.Close()
	if err := r.Nodes.each(func(id string, envelope []byte) error {
		res, err := update.ExecContext(ctx, envelope, id, r.UserID)
		if err != nil {
			return err
		}
		if changed, err := res.RowsAffected(); err != nil || changed == 1 {
			return err
		}
		return ErrNodesChanged
	}); err != nil {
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
	// Foreign keys end the sessions and API tokens of the removed devices, but not those without a device.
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
