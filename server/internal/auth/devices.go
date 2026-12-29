package auth

import (
	"context"
	"database/sql"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/devices"
	"pavilion/server/internal/identity"
)

// AddDevice registers the browser, binds the session to it and returns the new device cookie.
func (s *Service) AddDevice(ctx context.Context, p identity.Principal, authKey []byte, version int64, d Device, ip string) (string, error) {
	proof, err := s.ProvePassword(ctx, p, authKey, ip)
	if err != nil {
		return "", err
	}
	cookie, hash := newDeviceSecret(d.ID)
	return cookie, s.guarded(ctx, p, proof, version, func() (change, error) {
		return func(tx *sql.Tx) error {
			if err := removeOwn(ctx, tx, p, ip); err != nil {
				return err
			}
			if _, err := devices.Register(ctx, tx, devices.NewDevice{
				UserID: p.UserID, ID: d.ID, Name: d.Name, Kind: devices.KindWeb, PublicKey: d.PublicKey, IP: ip, SecretHash: hash, Envelope: d.Envelope,
			}); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE sessions SET device_id = ? WHERE id = ?`, d.ID, p.SessionID)
			return err
		}, nil
	})
}

// removeOwn deletes the device that the browser was before; p.DeviceID is only set by a valid device cookie.
func removeOwn(ctx context.Context, tx *sql.Tx, p identity.Principal, ip string) error {
	if p.DeviceID == "" {
		return nil
	}
	// Deleting a device also deletes the sessions bound to it.
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET device_id = NULL WHERE id = ?`, p.SessionID); err != nil {
		return err
	}
	return devices.Remove(ctx, tx, p.UserID, p.DeviceID, ip)
}

// RegisterCLI binds a new device to the API token, or returns the bound one for an exact repetition.
func (s *Service) RegisterCLI(ctx context.Context, tokens *admin.Tokens, p identity.Principal, authKey []byte, version int64, d Device, ip string) (devices.Device, error) {
	proof, err := s.ProvePassword(ctx, p, authKey, ip)
	if err != nil {
		return devices.Device{}, err
	}
	var out devices.Device
	err = s.guarded(ctx, p, proof, version, func() (change, error) {
		return func(tx *sql.Tx) error {
			bound, err := tokens.DeviceTx(ctx, tx, p.TokenID)
			if err != nil {
				return err
			}
			if bound != "" {
				if out, err = devices.Get(ctx, tx, p.UserID, bound); err != nil {
					return err
				}
				if out.ID != d.ID || !out.Matches(d.Name, devices.KindCLI, d.PublicKey, d.Envelope) {
					return admin.ErrTokenBound
				}
				return nil
			}
			if out, err = devices.Register(ctx, tx, devices.NewDevice{
				UserID: p.UserID, ID: d.ID, Name: d.Name, Kind: devices.KindCLI, PublicKey: d.PublicKey, IP: ip, Envelope: d.Envelope,
			}); err != nil {
				return err
			}
			return tokens.BindTx(ctx, tx, p.TokenID, d.ID)
		}, nil
	})
	return out, err
}
