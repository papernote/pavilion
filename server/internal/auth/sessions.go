package auth

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"pavilion/server/internal/devices"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/users"
)

const (
	sessionIdle     = 7 * 24 * time.Hour
	SessionLifetime = 30 * 24 * time.Hour
	seenInterval    = 5 * time.Minute
	maxUserAgent    = 256
)

type Client struct {
	IP        string
	UserAgent string
	// SessionID is the session that a new login replaces, if any.
	SessionID string
	// DeviceCookie returns the device cookie that belongs to the user, or "".
	DeviceCookie func(userID string) string
}

type Grant struct {
	UserID       string
	SessionID    string
	SessionToken string
	DeviceID     string
	DeviceCookie string // empty when the browser has no registered device
	// PasswordProven lets the browser open the vault and register itself without asking twice.
	PasswordProven bool
}

type Caller struct {
	identity.Principal
	CSRFToken string
}

func newDeviceSecret(deviceID string) (cookie string, hash []byte) {
	secret := newToken()
	return deviceID + "." + secret, digest([]byte(secret))
}

func deviceFromCookie(ctx context.Context, q users.Querier, userID, cookie string) (string, error) {
	id, secret, ok := strings.Cut(cookie, ".")
	if !ok {
		return "", nil
	}
	var hash []byte
	err := q.QueryRowContext(ctx, `SELECT secret_hash FROM devices WHERE id = ? AND user_id = ?`, id, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil || !equal(hash, digest([]byte(secret))) {
		return "", err
	}
	return id, nil
}

func (s *Service) trusted(ctx context.Context, account users.Account, c Client) (string, error) {
	if account.ID == "" {
		return "", nil
	}
	return deviceFromCookie(ctx, s.db.Read(), account.ID, c.DeviceCookie(account.ID))
}

// Authenticate resolves a session token; ok is false if it is unknown, expired or disabled.
func (s *Service) Authenticate(ctx context.Context, token string, c Client) (caller Caller, ok bool, err error) {
	if token == "" {
		return Caller{}, false, nil
	}
	var role string
	var disabled bool
	var deviceID sql.NullString
	var seen, expires int64
	err = s.db.Read().QueryRowContext(ctx, `SELECT s.id, s.csrf_token, s.user_id, s.last_seen_at, s.expires_at, u.username, u.role, u.disabled, d.id
		FROM sessions s JOIN users u ON u.id = s.user_id LEFT JOIN devices d ON d.id = s.device_id AND d.user_id = s.user_id
		WHERE s.token_hash = ?`, digest([]byte(token))).Scan(&caller.SessionID, &caller.CSRFToken, &caller.UserID, &seen, &expires,
		&caller.Username, &role, &disabled, &deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return Caller{}, false, nil
	}
	if err != nil {
		return Caller{}, false, err
	}
	now := time.Now()
	if disabled || now.UnixMilli() >= expires || now.Add(-sessionIdle).UnixMilli() >= seen {
		return Caller{}, false, nil
	}
	caller.Admin = role == users.RoleAdmin
	proven, err := deviceFromCookie(ctx, s.db.Read(), caller.UserID, c.DeviceCookie(caller.UserID))
	if err != nil {
		return Caller{}, false, err
	}
	if proven == deviceID.String {
		caller.DeviceID = proven
	}
	if now.Sub(time.UnixMilli(seen)) >= seenInterval {
		if err := s.touch(ctx, caller, c.IP, now); err != nil {
			s.log.Warn("could not update last seen time", "error", err)
		}
	}
	return caller, true, nil
}

func (s *Service) touch(ctx context.Context, c Caller, ip string, now time.Time) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ?, ip = ? WHERE id = ?`, now.UnixMilli(), ip, c.SessionID); err != nil {
			return err
		}
		return touchDevice(ctx, tx, c.DeviceID, ip, now)
	})
}

func touchDevice(ctx context.Context, tx *sql.Tx, id, ip string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, last_ip = ? WHERE id = ?`, now.UnixMilli(), ip, id)
	return err
}

// openSession creates a session for a proven user; deviceCookie must already be verified.
func openSession(ctx context.Context, tx *sql.Tx, userID, deviceID, deviceCookie string, c Client) (Grant, error) {
	g := Grant{UserID: userID, SessionID: newID(), SessionToken: newToken(), DeviceID: deviceID, DeviceCookie: deviceCookie}
	now := time.Now()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, c.SessionID); err != nil {
		return Grant{}, err
	}
	agent := strings.ToValidUTF8(c.UserAgent[:min(len(c.UserAgent), maxUserAgent)], "")
	if _, err := tx.ExecContext(ctx, `INSERT INTO sessions (id, token_hash, csrf_token, user_id, device_id, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, g.SessionID, digest([]byte(g.SessionToken)), newToken(), userID,
		sql.NullString{String: deviceID, Valid: deviceID != ""}, now.UnixMilli(), now.UnixMilli(), now.Add(SessionLifetime).UnixMilli(), c.IP, agent); err != nil {
		return Grant{}, err
	}
	if err := touchDevice(ctx, tx, deviceID, c.IP, now); err != nil {
		return Grant{}, err
	}
	_, err := tx.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, now.UnixMilli(), userID)
	return g, err
}

// The code is checked only after the password; failures before that look identical.
func (s *Service) Login(ctx context.Context, username string, authKey []byte, code string, c Client) (Grant, error) {
	username = users.NormalizeUsername(username)
	account, found, err := s.lookup(ctx, username)
	if err != nil {
		return Grant{}, err
	}
	trusted, err := s.trusted(ctx, account, c)
	if err != nil {
		return Grant{}, err
	}
	succeeded, err := s.begin(loginClass, username, c.IP, trusted)
	if err != nil {
		return Grant{}, err
	}
	ok, err := s.hasher.verify(ctx, account.Password.AuthHash, authKey)
	if err != nil {
		return Grant{}, err
	}
	if !ok || !found || account.Disabled {
		return Grant{}, s.loginFailed(ctx, account.ID, "login_failed", c.IP)
	}
	var step int64
	if account.TOTPSecret != nil {
		if step, err = s.checkTOTP(ctx, account, code, trusted, c.IP); err != nil {
			return Grant{}, err
		}
	}
	var g Grant
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		current, err := users.ByID(ctx, tx, account.ID)
		if err != nil {
			return err
		}
		if current.Disabled || current.Password.AuthHash != account.Password.AuthHash || !equal(current.TOTPSecret, account.TOTPSecret) {
			return ErrUnauthorized
		}
		if account.TOTPSecret != nil {
			if err := useTOTPStep(ctx, tx, account.ID, step); err != nil {
				return err
			}
		}
		g, err = loginTx(ctx, tx, account.ID, "login", c)
		return err
	})
	if err != nil {
		return Grant{}, err
	}
	succeeded()
	g.PasswordProven = true
	return g, nil
}

func loginTx(ctx context.Context, tx *sql.Tx, userID, event string, c Client) (Grant, error) {
	cookie := c.DeviceCookie(userID)
	deviceID, err := deviceFromCookie(ctx, tx, userID, cookie)
	if err != nil {
		return Grant{}, err
	}
	if deviceID == "" {
		cookie = ""
	}
	g, err := openSession(ctx, tx, userID, deviceID, cookie, c)
	if err != nil {
		return Grant{}, err
	}
	return g, recordTx(ctx, tx, userID, event, c.IP, "")
}

func (s *Service) loginFailed(ctx context.Context, userID, event, ip string) error {
	if err := s.record(ctx, userID, event, ip); err != nil {
		return err
	}
	return ErrUnauthorized
}

func (s *Service) Logout(ctx context.Context, p identity.Principal, ip string) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, p.SessionID); err != nil {
			return err
		}
		return recordTx(ctx, tx, p.UserID, "logout", ip, "")
	})
}

type Vault struct {
	Version          int64
	KDF              users.KDF
	PasswordEnvelope []byte // nil unless the password was just proven
	PasswordCheck    []byte
	DeviceEnvelope   []byte // nil without a device
	AccountPrivate   []byte
}

const envelopePrefix = 2 + 12 // version, algorithm and nonce

// passwordCheck lets only someone who holds the vault key, and so can rebuild the envelope, test a password.
func passwordCheck(envelope []byte) []byte {
	return slices.Concat(envelope[:envelopePrefix], digest(envelope))
}

type State struct {
	User             users.User
	CSRFToken        string
	AccountPublicKey []byte
	Device           *devices.Device
	Vault            *Vault // nil without a device, unless the password was just proven
}

// deviceID must come from a verified device cookie, or be empty.
func (s *Service) State(ctx context.Context, userID, sessionID, deviceID string, passwordProven bool) (State, error) {
	tx, err := s.db.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	var st State
	err = tx.QueryRowContext(ctx, `SELECT csrf_token FROM sessions WHERE id = ? AND user_id = ?`, sessionID, userID).Scan(&st.CSRFToken)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, ErrUnauthorized
	}
	if err != nil {
		return State{}, err
	}
	if st.User, err = users.Get(ctx, tx, userID); err != nil {
		return State{}, err
	}
	account, err := users.ByID(ctx, tx, userID)
	if err != nil {
		return State{}, err
	}
	st.AccountPublicKey = account.AccountPublicKey
	d, err := devices.Get(ctx, tx, userID, deviceID)
	switch {
	case err == nil:
		st.Device = &d
	case !errors.Is(err, devices.ErrNotFound):
		return State{}, err
	case !passwordProven:
		return st, nil
	}
	st.Vault = &Vault{
		Version: account.VaultVersion, KDF: account.Password.KDF, PasswordCheck: passwordCheck(account.Password.Envelope),
		DeviceEnvelope: d.Envelope, AccountPrivate: account.AccountPrivate,
	}
	if passwordProven {
		st.Vault.PasswordEnvelope = account.Password.Envelope
	}
	return st, nil
}

type Session struct {
	ID         string `json:"id"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	IP         string `json:"ip"`
	UserAgent  string `json:"user_agent"`
	Current    bool   `json:"current"`
}

func (s *Service) Sessions(ctx context.Context, p identity.Principal) ([]Session, error) {
	now := time.Now()
	rows, err := s.db.Read().QueryContext(ctx, `SELECT id, created_at, last_seen_at, ip, user_agent FROM sessions
		WHERE user_id = ? AND expires_at > ? AND last_seen_at > ? ORDER BY last_seen_at DESC, id`,
		p.UserID, now.UnixMilli(), now.Add(-sessionIdle).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var x Session
		if err := rows.Scan(&x.ID, &x.CreatedAt, &x.LastSeenAt, &x.IP, &x.UserAgent); err != nil {
			return nil, err
		}
		x.Current = x.ID == p.SessionID
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) RevokeSession(ctx context.Context, p identity.Principal, id, ip string) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, p); err != nil {
			return err
		}
		if err := deleteOwned(ctx, tx, `DELETE FROM sessions WHERE id = ? AND user_id = ?`, id, p.UserID); err != nil {
			return err
		}
		return recordTx(ctx, tx, p.UserID, "session_revoked", ip, id)
	})
}

func deleteOwned(ctx context.Context, tx *sql.Tx, query, id, userID string) error {
	res, err := tx.ExecContext(ctx, query, id, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}
