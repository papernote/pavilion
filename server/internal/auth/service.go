// Package auth handles registration, login, sessions, passkeys, recovery and rate limiting.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/users"
)

const saltSecretKey = "prelogin_secret"

var (
	ErrUnauthorized       = errors.New("invalid credentials")
	ErrWrongPassword      = errors.New("the password is wrong")
	ErrRegistrationClosed = errors.New("registration needs a valid setup token or invite")
	ErrInvalidUsername    = errors.New("username must be 3 to 32 characters from a-z, 0-9, dot, underscore and hyphen")
	ErrNotFound           = errors.New("not found")
	ErrChanged            = errors.New("the account changed in the meantime; try again")
	ErrNoPasskeys         = errors.New("passkeys need a public_url with a domain name")
	ErrPasskey            = errors.New("the passkey response is not valid")
	ErrPasskeyExists      = errors.New("this passkey is already registered")
)

type Options struct {
	DB       *database.DB
	Settings *admin.SettingsStore
	Log      *slog.Logger
	Origin   *url.URL
	// SetupToken authorizes the first registration; empty refuses it.
	SetupToken string
}

type Service struct {
	db         *database.DB
	settings   *admin.SettingsStore
	log        *slog.Logger
	setupToken string
	limits     *Limiter
	hasher     hasher
	webauthn   *webauthn.WebAuthn // nil when public_url is an IP address
	challenges *challenges

	saltMu     sync.Mutex
	saltSecret []byte
}

func New(o Options) *Service {
	s := &Service{
		db: o.DB, settings: o.Settings, log: o.Log, setupToken: o.SetupToken,
		limits: NewLimiter(), hasher: newHasher(), challenges: newChallenges(),
	}
	var err error
	if s.webauthn, err = newWebAuthn(o.Origin); err != nil {
		s.webauthn = nil
		s.log.Warn("passkeys are unavailable", "reason", err)
	}
	return s
}

// NewSetupToken returns a token while no user exists, and "" afterwards.
func NewSetupToken(ctx context.Context, db *database.DB) (string, error) {
	exists, err := users.Any(ctx, db.Read())
	if err != nil || exists {
		return "", err
	}
	return newToken(), nil
}

// Status reports whether a user exists and whether anyone may register.
func (s *Service) Status(ctx context.Context) (initialized, open bool, err error) {
	if initialized, err = users.Any(ctx, s.db.Read()); err != nil {
		return false, false, err
	}
	settings, err := s.settings.Get(ctx)
	return initialized, settings.RegistrationOpen, err
}

// Prelogin returns the derivation parameters, or stable fake ones for unknown users.
func (s *Service) Prelogin(ctx context.Context, username string, c Client) (users.KDF, error) {
	username = users.NormalizeUsername(username)
	account, found, err := s.lookup(ctx, username)
	if err != nil {
		return users.KDF{}, err
	}
	trusted, err := s.trusted(ctx, account, c)
	if err != nil {
		return users.KDF{}, err
	}
	if _, err := s.begin(preloginClass, username, c.IP, trusted); err != nil {
		return users.KDF{}, err
	}
	fake, err := s.fakeSalt(ctx, username)
	if err != nil {
		return users.KDF{}, err
	}
	if found {
		return account.Password.KDF, nil
	}
	return users.DefaultKDF(fake), nil
}

func (s *Service) fakeSalt(ctx context.Context, username string) ([]byte, error) {
	secret, err := s.loadSaltSecret(ctx)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(username))
	return mac.Sum(nil)[:16], nil
}

func (s *Service) loadSaltSecret(ctx context.Context) ([]byte, error) {
	s.saltMu.Lock()
	defer s.saltMu.Unlock()
	if s.saltSecret != nil {
		return s.saltSecret, nil
	}
	var stored string
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT DO NOTHING`,
			saltSecretKey, hex.EncodeToString(randomBytes(32))); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, saltSecretKey).Scan(&stored)
	})
	if err != nil {
		return nil, err
	}
	secret, err := hex.DecodeString(stored)
	if err != nil {
		return nil, err
	}
	s.saltSecret = secret
	return secret, nil
}

// lookup returns a stand-in account for unknown names, so callers do the same work for both.
func (s *Service) lookup(ctx context.Context, username string) (users.Account, bool, error) {
	account, err := users.ByUsername(ctx, s.db.Read(), username)
	if errors.Is(err, users.ErrNotFound) {
		return users.Account{
			Password: users.Password{AuthHash: dummyHash},
			Recovery: users.Recovery{Hash: make([]byte, sha256.Size)},
		}, false, nil
	}
	return account, err == nil, err
}

// Proof shows that the caller entered the current password; it is void once the password changes.
type Proof struct{ authHash string }

// ProvePassword verifies the current password of an authenticated caller.
func (s *Service) ProvePassword(ctx context.Context, p identity.Principal, authKey []byte, ip string) (Proof, error) {
	// Counted per session or API token, so that a stolen one cannot lock out the others.
	succeeded, err := s.beginOwn("check|"+p.UserID+"|"+p.SessionID+"|"+p.TokenID, ownRule)
	if err != nil {
		return Proof{}, err
	}
	account, err := users.ByID(ctx, s.db.Read(), p.UserID)
	if err != nil {
		return Proof{}, err
	}
	ok, err := s.hasher.verify(ctx, account.Password.AuthHash, authKey)
	if err != nil {
		return Proof{}, err
	}
	if !ok {
		if err := s.record(ctx, p.UserID, "credential_check_failed", ip); err != nil {
			return Proof{}, err
		}
		return Proof{}, ErrWrongPassword
	}
	succeeded()
	return Proof{account.Password.AuthHash}, nil
}

// checkUnchanged fails when the password changed after ProvePassword verified it.
func checkUnchanged(ctx context.Context, tx *sql.Tx, userID, authHash string) error {
	var current string
	if err := tx.QueryRowContext(ctx, `SELECT auth_hash FROM users WHERE id = ?`, userID).Scan(&current); err != nil {
		return err
	}
	if current != authHash {
		return ErrChanged
	}
	return nil
}

func (s *Service) record(ctx context.Context, userID, kind, ip string) error {
	return admin.Record(ctx, s.db, admin.Event{UserID: userID, Type: kind, IP: ip})
}

func recordTx(ctx context.Context, tx *sql.Tx, userID, kind, ip, detail string) error {
	return admin.RecordTx(ctx, tx, admin.Event{UserID: userID, Type: kind, IP: ip, Detail: detail})
}

// Cleanup deletes expired sessions and recovery tokens.
func Cleanup(ctx context.Context, db *database.DB) error {
	now := time.Now()
	return db.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ? OR last_seen_at <= ?`,
			now.UnixMilli(), now.Add(-sessionIdle).UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM recovery_tokens WHERE expires_at <= ?`, now.UnixMilli())
		return err
	})
}
