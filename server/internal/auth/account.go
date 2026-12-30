package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/devices"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/users"
)

const recoveryLifetime = 10 * time.Minute

// Device is a browser that brings the vault key sealed to itself.
type Device struct {
	ID        string
	Name      string
	PublicKey []byte
	Envelope  []byte
}

type Registration struct {
	UserID           string
	Username         string
	SetupToken       string
	Invite           string
	KDF              users.KDF
	AuthKey          []byte
	PasswordEnvelope []byte
	RecoveryEnvelope []byte
	RecoveryAuth     []byte
	AccountPublicKey []byte
	AccountPrivate   []byte
	Device           Device
}

// Register creates an account, or opens a session for an exact repetition of a registration that succeeded.
func (s *Service) Register(ctx context.Context, r Registration, c Client) (Grant, error) {
	r.Username = users.NormalizeUsername(r.Username)
	key := "register|ip|" + network(c.IP)
	if err := s.limits.Allow(key, registerRule); err != nil {
		return Grant{}, err
	}
	g, repeated, err := s.repeatRegistration(ctx, r, c)
	if err != nil || repeated {
		return g, err
	}
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return Grant{}, err
	}
	if _, _, err := s.admit(ctx, s.db.Read(), settings, r); err != nil {
		return Grant{}, err
	}
	if !users.ValidUsername(r.Username) {
		return Grant{}, ErrInvalidUsername
	}
	hash, err := s.hasher.hash(ctx, r.AuthKey)
	if err != nil {
		return Grant{}, err
	}
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		settings, err := s.settings.GetTx(ctx, tx)
		if err != nil {
			return err
		}
		role, invite, err := s.admit(ctx, tx, settings, r)
		if err != nil {
			return err
		}
		if err := users.Create(ctx, tx, users.Account{
			ID: r.UserID, Username: r.Username, Role: role, QuotaBytes: settings.DefaultQuotaBytes, VaultVersion: 1,
			Password:         users.Password{KDF: r.KDF, AuthHash: hash, Envelope: r.PasswordEnvelope},
			Recovery:         users.Recovery{Hash: digest(r.RecoveryAuth), Envelope: r.RecoveryEnvelope},
			AccountPublicKey: r.AccountPublicKey, AccountPrivate: r.AccountPrivate,
		}); err != nil {
			return err
		}
		if invite != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE invites SET used_by = ? WHERE id = ?`, r.UserID, invite); err != nil {
				return err
			}
		}
		if err := recordTx(ctx, tx, r.UserID, "register", c.IP, role); err != nil {
			return err
		}
		g, err = enrol(ctx, tx, r.UserID, r.Device, c)
		return err
	})
	if err != nil {
		return Grant{}, err
	}
	s.limits.refund(key)
	return g, nil
}

// admit decides whether a registration is allowed, before anything reveals whether the username exists.
func (s *Service) admit(ctx context.Context, q users.Querier, settings admin.Settings, r Registration) (role, invite string, err error) {
	initialized, err := users.Any(ctx, q)
	if err != nil {
		return "", "", err
	}
	if !initialized {
		if s.setupToken == "" || !equal(digest([]byte(s.setupToken)), digest([]byte(r.SetupToken))) {
			return "", "", ErrRegistrationClosed
		}
		return users.RoleAdmin, "", nil
	}
	if settings.RegistrationOpen {
		return users.RoleUser, "", nil
	}
	err = q.QueryRowContext(ctx, `SELECT id FROM invites WHERE code_hash = ? AND used_by IS NULL AND (expires_at IS NULL OR expires_at > ?)`,
		digest([]byte(r.Invite)), time.Now().UnixMilli()).Scan(&invite)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrRegistrationClosed
	}
	return users.RoleUser, invite, err
}

// enrol adds a browser device and opens its session.
func enrol(ctx context.Context, tx *sql.Tx, userID string, d Device, c Client) (Grant, error) {
	cookie, hash := newDeviceSecret(d.ID)
	if _, err := devices.Register(ctx, tx, devices.NewDevice{
		UserID: userID, ID: d.ID, Name: d.Name, Kind: devices.KindWeb, PublicKey: d.PublicKey, IP: c.IP, SecretHash: hash, Envelope: d.Envelope,
	}); err != nil {
		return Grant{}, err
	}
	return openSession(ctx, tx, userID, d.ID, cookie, c)
}

// sameRegistration includes the recovery proof, because a repetition gets the credential of the device.
func sameRegistration(ctx context.Context, q users.Querier, r Registration) (users.Account, bool, error) {
	a, err := users.ByID(ctx, q, r.UserID)
	if errors.Is(err, users.ErrNotFound) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	d, err := devices.Get(ctx, q, r.UserID, r.Device.ID)
	if errors.Is(err, devices.ErrNotFound) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	return a, !a.Disabled && a.Username == r.Username && a.VaultVersion == 1 && a.TOTPSecret == nil &&
		equal(a.Recovery.Hash, digest(r.RecoveryAuth)) && equal(a.Recovery.Envelope, r.RecoveryEnvelope) &&
		equal(a.Password.Envelope, r.PasswordEnvelope) && a.Password.KDF.Equal(r.KDF) &&
		equal(a.AccountPublicKey, r.AccountPublicKey) && equal(a.AccountPrivate, r.AccountPrivate) &&
		d.Matches(r.Device.Name, devices.KindWeb, r.Device.PublicKey, r.Device.Envelope), nil
}

func (s *Service) repeatRegistration(ctx context.Context, r Registration, c Client) (Grant, bool, error) {
	account, same, err := sameRegistration(ctx, s.db.Read(), r)
	if err != nil || !same {
		return Grant{}, false, err
	}
	if ok, err := s.hasher.verify(ctx, account.Password.AuthHash, r.AuthKey); err != nil || !ok {
		return Grant{}, false, err
	}
	var g Grant
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		if _, same, err := sameRegistration(ctx, tx, r); err != nil {
			return err
		} else if !same {
			return ErrChanged
		}
		cookie, hash := newDeviceSecret(r.Device.ID)
		if err := devices.SetSecret(ctx, tx, r.Device.ID, hash); err != nil {
			return err
		}
		if g, err = openSession(ctx, tx, r.UserID, r.Device.ID, cookie, c); err != nil {
			return err
		}
		return recordTx(ctx, tx, r.UserID, "login", c.IP, "repeated registration")
	})
	return g, true, err
}

// change is applied in the transaction that has checked the caller again.
type change func(tx *sql.Tx) error

// proven runs a change that needs the current password and unchanged rights of the caller.
func (s *Service) proven(ctx context.Context, p identity.Principal, proof Proof, apply change) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, p); err != nil {
			return err
		}
		if err := checkUnchanged(ctx, tx, p.UserID, proof.authHash); err != nil {
			return err
		}
		return apply(tx)
	})
}

// guarded is proven for changes that also need an unchanged vault version.
func (s *Service) guarded(ctx context.Context, p identity.Principal, proof Proof, version int64, prepare func() (change, error)) error {
	apply, err := prepare()
	if err != nil {
		return err
	}
	return s.proven(ctx, p, proof, func(tx *sql.Tx) error {
		if err := users.CheckVersion(ctx, tx, p.UserID, version); err != nil {
			return err
		}
		return apply(tx)
	})
}

// PasswordChange carries the same vault key sealed under a new password.
type PasswordChange struct {
	CurrentAuthKey []byte
	VaultVersion   int64
	KDF            users.KDF
	AuthKey        []byte
	Envelope       []byte
}

// ChangePassword also revokes all other sessions.
func (s *Service) ChangePassword(ctx context.Context, p identity.Principal, r PasswordChange, ip string) error {
	proof, err := s.ProvePassword(ctx, p, r.CurrentAuthKey, ip)
	if err != nil {
		return err
	}
	return s.guarded(ctx, p, proof, r.VaultVersion, func() (change, error) {
		hash, err := s.hasher.hash(ctx, r.AuthKey)
		return func(tx *sql.Tx) error {
			if err := users.SetPassword(ctx, tx, p.UserID, users.Password{KDF: r.KDF, AuthHash: hash, Envelope: r.Envelope}); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id <> ?`, p.UserID, p.SessionID); err != nil {
				return err
			}
			return recordTx(ctx, tx, p.UserID, "password_changed", ip, "")
		}, err
	})
}

// RecoveryChange carries the same vault key sealed under a new recovery key.
type RecoveryChange struct {
	CurrentAuthKey []byte
	VaultVersion   int64
	Envelope       []byte
	RecoveryAuth   []byte
}

func (s *Service) ChangeRecovery(ctx context.Context, p identity.Principal, r RecoveryChange, ip string) error {
	proof, err := s.ProvePassword(ctx, p, r.CurrentAuthKey, ip)
	if err != nil {
		return err
	}
	return s.guarded(ctx, p, proof, r.VaultVersion, func() (change, error) {
		return func(tx *sql.Tx) error {
			if err := users.SetRecovery(ctx, tx, p.UserID, users.Recovery{Hash: digest(r.RecoveryAuth), Envelope: r.Envelope}); err != nil {
				return err
			}
			return recordTx(ctx, tx, p.UserID, "recovery_key_changed", ip, "")
		}, nil
	})
}

// VaultRotation carries everything sealed again under the new vault key.
type VaultRotation struct {
	Proof            Proof
	FromVersion      int64
	Nodes            *devices.NodeKeys
	Safes            []devices.SafeReplacement
	DeviceEnvelope   []byte
	KDF              users.KDF
	AuthKey          []byte
	PasswordEnvelope []byte
	RecoveryEnvelope []byte
	RecoveryAuth     []byte
	AccountPrivate   []byte
}

func (s *Service) RotateVault(ctx context.Context, p identity.Principal, r VaultRotation, ip string) error {
	return s.guarded(ctx, p, r.Proof, r.FromVersion, func() (change, error) {
		hash, err := s.hasher.hash(ctx, r.AuthKey)
		return func(tx *sql.Tx) error {
			return devices.Rotate(ctx, tx, devices.Rotation{
				UserID: p.UserID, DeviceID: p.DeviceID, SessionID: p.SessionID, FromVersion: r.FromVersion, Nodes: r.Nodes, Safes: r.Safes, DeviceEnvelope: r.DeviceEnvelope,
				Password:       users.Password{KDF: r.KDF, AuthHash: hash, Envelope: r.PasswordEnvelope},
				Recovery:       users.Recovery{Hash: digest(r.RecoveryAuth), Envelope: r.RecoveryEnvelope},
				AccountPrivate: r.AccountPrivate, IP: ip,
			})
		}, err
	})
}

// RecoveryStart is what the holder of the recovery key needs to open the vault key.
type RecoveryStart struct {
	Token            string
	UserID           string
	VaultVersion     int64
	Envelope         []byte
	AccountPublicKey []byte
	AccountPrivate   []byte
}

func (s *Service) StartRecovery(ctx context.Context, username string, recoveryAuth []byte, c Client) (RecoveryStart, error) {
	username = users.NormalizeUsername(username)
	account, found, err := s.lookup(ctx, username)
	if err != nil {
		return RecoveryStart{}, err
	}
	trusted, err := s.trusted(ctx, account, c)
	if err != nil {
		return RecoveryStart{}, err
	}
	succeeded, err := s.begin(recoveryClass, username, c.IP, trusted)
	if err != nil {
		return RecoveryStart{}, err
	}
	hash := digest(recoveryAuth)
	if !equal(account.Recovery.Hash, hash) || !found || account.Disabled {
		return RecoveryStart{}, s.loginFailed(ctx, account.ID, "recovery_failed", c.IP)
	}
	var out RecoveryStart
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		a, err := users.ByID(ctx, tx, account.ID)
		if err != nil {
			return err
		}
		if a.Disabled || !equal(a.Recovery.Hash, hash) {
			return ErrUnauthorized
		}
		out = RecoveryStart{newToken(), a.ID, a.VaultVersion, a.Recovery.Envelope, a.AccountPublicKey, a.AccountPrivate}
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_tokens (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
			digest([]byte(out.Token)), a.ID, time.Now().Add(recoveryLifetime).UnixMilli()); err != nil {
			return err
		}
		return recordTx(ctx, tx, a.ID, "recovery_started", c.IP, "")
	})
	if err != nil {
		return RecoveryStart{}, err
	}
	succeeded()
	return out, nil
}

type RecoveryFinish struct {
	Token            string
	VaultVersion     int64
	KDF              users.KDF
	AuthKey          []byte
	PasswordEnvelope []byte
	RecoveryEnvelope []byte
	RecoveryAuth     []byte
	Device           Device
}

// FinishRecovery consumes the token, revokes every previous session, device, passkey and API token, and turns two-factor sign-in off.
func (s *Service) FinishRecovery(ctx context.Context, r RecoveryFinish, c Client) (Grant, error) {
	key := "recovery-finish|ip|" + network(c.IP)
	if err := s.limits.Allow(key, finishRule); err != nil {
		return Grant{}, err
	}
	if _, err := recoveryUser(ctx, s.db.Read(), r.Token); err != nil {
		return Grant{}, err
	}
	hash, err := s.hasher.hash(ctx, r.AuthKey)
	if err != nil {
		return Grant{}, err
	}
	var g Grant
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		userID, err := recoveryUser(ctx, tx, r.Token)
		if err != nil {
			return err
		}
		if err := users.CheckVersion(ctx, tx, userID, r.VaultVersion); err != nil {
			return err
		}
		if err := users.SetPassword(ctx, tx, userID, users.Password{KDF: r.KDF, AuthHash: hash, Envelope: r.PasswordEnvelope}); err != nil {
			return err
		}
		if err := users.SetRecovery(ctx, tx, userID, users.Recovery{Hash: digest(r.RecoveryAuth), Envelope: r.RecoveryEnvelope}); err != nil {
			return err
		}
		for _, table := range []string{"sessions", "passkeys", "api_tokens"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id = ?`, userID); err != nil {
				return err
			}
		}
		if err := devices.RemoveAll(ctx, tx, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET totp_secret = NULL WHERE id = ?`, userID); err != nil {
			return err
		}
		if err := recordTx(ctx, tx, userID, "account_recovered", c.IP, ""); err != nil {
			return err
		}
		g, err = enrol(ctx, tx, userID, r.Device, c)
		return err
	})
	if err != nil {
		return Grant{}, err
	}
	s.limits.refund(key)
	return g, nil
}

func recoveryUser(ctx context.Context, q users.Querier, token string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT u.id FROM recovery_tokens t JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = ? AND t.expires_at > ? AND u.disabled = 0`, digest([]byte(token)), time.Now().UnixMilli()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUnauthorized
	}
	return id, err
}
