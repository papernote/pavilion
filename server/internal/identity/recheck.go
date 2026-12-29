package identity

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var (
	ErrSignedOut     = errors.New("the session or API token is no longer valid")
	ErrNotAdmin      = errors.New("administrator access required")
	ErrDeviceRemoved = errors.New("this device was removed")
)

// Recheck fails when the caller lost, since authentication, any right that p claims.
func Recheck(ctx context.Context, tx *sql.Tx, p Principal) error {
	query, id := `SELECT u.role, u.disabled, d.id FROM sessions c JOIN users u ON u.id = c.user_id
		LEFT JOIN devices d ON d.id = c.device_id AND d.user_id = u.id
		WHERE c.id = ? AND c.user_id = ? AND c.expires_at > ?`, p.SessionID
	if p.TokenID != "" {
		query, id = `SELECT u.role, u.disabled, d.id FROM api_tokens c JOIN users u ON u.id = c.user_id
			LEFT JOIN devices d ON d.id = c.device_id AND d.user_id = u.id
			WHERE c.id = ? AND c.user_id = ? AND (c.expires_at IS NULL OR c.expires_at > ?)`, p.TokenID
	}
	var role string
	var disabled bool
	var device sql.NullString
	err := tx.QueryRowContext(ctx, query, id, p.UserID, time.Now().UnixMilli()).Scan(&role, &disabled, &device)
	if errors.Is(err, sql.ErrNoRows) || err == nil && disabled {
		return ErrSignedOut
	}
	if err != nil {
		return err
	}
	if p.Admin && role != "admin" {
		return ErrNotAdmin
	}
	if p.DeviceID != "" && device.String != p.DeviceID {
		return ErrDeviceRemoved
	}
	return nil
}
