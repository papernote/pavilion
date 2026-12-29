// Package devices keeps the devices of a user and rotates the vault key.
package devices

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/users"
)

const (
	KindWeb = "web"
	KindCLI = "cli"
)

var (
	ErrNotFound     = errors.New("device not found")
	ErrExists       = errors.New("device ID is already in use")
	ErrNodesChanged = errors.New("the set of files changed; reload and try again")
)

type Device struct {
	ID         string
	UserID     string
	Name       string
	Kind       string
	PublicKey  []byte
	Envelope   []byte // the vault key, sealed to the device
	CreatedAt  int64
	LastSeenAt int64
	LastIP     string
}

// Matches reports whether a repeated registration describes the same device.
func (d Device) Matches(name, kind string, publicKey, envelope []byte) bool {
	return d.Name == name && d.Kind == kind && bytes.Equal(d.PublicKey, publicKey) && bytes.Equal(d.Envelope, envelope)
}

const columns = `id, user_id, name, kind, public_key, envelope, created_at, last_seen_at, last_ip`

func scan(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	err := row.Scan(&d.ID, &d.UserID, &d.Name, &d.Kind, &d.PublicKey, &d.Envelope, &d.CreatedAt, &d.LastSeenAt, &d.LastIP)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

// Get returns a device of the user; devices of others are ErrNotFound.
func Get(ctx context.Context, q users.Querier, userID, id string) (Device, error) {
	return scan(q.QueryRowContext(ctx, `SELECT `+columns+` FROM devices WHERE id = ? AND user_id = ?`, id, userID))
}

func List(ctx context.Context, q users.Querier, userID string) ([]Device, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+columns+` FROM devices WHERE user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type NewDevice struct {
	UserID     string
	ID         string
	Name       string
	Kind       string
	PublicKey  []byte
	IP         string
	SecretHash []byte // nil for CLI devices, which are bound to an API token instead
	Envelope   []byte
}

// Register adds a device and fails with ErrExists for any used ID, so a retry must prove ownership first.
func Register(ctx context.Context, tx *sql.Tx, n NewDevice) (Device, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = ?)`, n.ID).Scan(&exists); err != nil {
		return Device{}, err
	}
	if exists {
		return Device{}, ErrExists
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO devices (id, user_id, name, kind, public_key, secret_hash, envelope, created_at, last_seen_at, last_ip)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8, ?9)`,
		n.ID, n.UserID, n.Name, n.Kind, n.PublicKey, n.SecretHash, n.Envelope, time.Now().UnixMilli(), n.IP); err != nil {
		return Device{}, err
	}
	if err := record(ctx, tx, n.UserID, "device_registered", n.IP, n.ID); err != nil {
		return Device{}, err
	}
	return Get(ctx, tx, n.UserID, n.ID)
}

func record(ctx context.Context, tx *sql.Tx, userID, kind, ip, detail string) error {
	return admin.RecordTx(ctx, tx, admin.Event{UserID: userID, Type: kind, IP: ip, Detail: detail})
}

// SetSecret replaces the stored hash of the device cookie secret.
func SetSecret(ctx context.Context, tx *sql.Tx, id string, hash []byte) error {
	_, err := tx.ExecContext(ctx, `UPDATE devices SET secret_hash = ? WHERE id = ?`, hash, id)
	return err
}

// Remove deletes a device; foreign keys delete its sessions and API tokens.
func Remove(ctx context.Context, tx *sql.Tx, userID, id, ip string) error {
	if _, err := Get(ctx, tx, userID, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id); err != nil {
		return err
	}
	return record(ctx, tx, userID, "device_removed", ip, id)
}

// RemoveAll deletes every device of the user.
func RemoveAll(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE user_id = ?`, userID)
	return err
}
