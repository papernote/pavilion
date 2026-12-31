package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"pavilion/server/internal/identity"
	"pavilion/server/internal/users"
)

const (
	challengeLifetime = 5 * time.Minute
	maxChallenges     = 10000
	maxPasskeys       = 20
)

func newWebAuthn(origin *url.URL) (*webauthn.WebAuthn, error) {
	// Browsers leave the default port out of the origin.
	allowed := *origin
	if port := origin.Port(); origin.Scheme == "https" && port == "443" || origin.Scheme == "http" && port == "80" {
		allowed.Host = origin.Host[:len(origin.Host)-len(port)-1]
	}
	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: challengeLifetime, TimeoutUVD: challengeLifetime}
	return webauthn.New(&webauthn.Config{
		RPID:                  origin.Hostname(),
		RPDisplayName:         "Pavilion",
		RPOrigins:             []string{allowed.String()},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
	})
}

type challenge struct {
	data      webauthn.SessionData
	sessionID string // empty for logins
	expires   time.Time
}

// challenges are kept in memory because a restart may safely cancel them.
type challenges struct {
	mu    sync.Mutex
	items map[string]challenge
}

func newChallenges() *challenges { return &challenges{items: map[string]challenge{}} }

func (c *challenges) put(data *webauthn.SessionData, sessionID string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if len(c.items) >= maxChallenges {
		for id, x := range c.items {
			if !now.Before(x.expires) {
				delete(c.items, id)
			}
		}
		for id := range c.items {
			if len(c.items) < maxChallenges {
				break
			}
			delete(c.items, id)
		}
	}
	id := newID()
	c.items[id] = challenge{*data, sessionID, now.Add(challengeLifetime)}
	return id
}

// take removes the challenge, so each one can be used only once, even by a failed attempt.
func (c *challenges) take(id, sessionID string) (webauthn.SessionData, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	x, ok := c.items[id]
	if !ok || x.sessionID != sessionID {
		return webauthn.SessionData{}, false
	}
	delete(c.items, id)
	return x.data, time.Now().Before(x.expires)
}

type passkeyUser struct {
	id          string
	username    string
	disabled    bool
	rows        []string
	credentials []webauthn.Credential
}

func (u *passkeyUser) WebAuthnID() []byte {
	id, _ := hex.DecodeString(u.id)
	return id
}
func (u *passkeyUser) WebAuthnName() string                       { return u.username }
func (u *passkeyUser) WebAuthnDisplayName() string                { return u.username }
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (u *passkeyUser) row(credentialID []byte) (string, webauthn.Credential, bool) {
	for i, c := range u.credentials {
		if bytes.Equal(c.ID, credentialID) {
			return u.rows[i], c, true
		}
	}
	return "", webauthn.Credential{}, false
}

func loadPasskeyUser(ctx context.Context, q users.Querier, id string) (*passkeyUser, error) {
	u := &passkeyUser{id: id}
	err := q.QueryRowContext(ctx, `SELECT username, disabled FROM users WHERE id = ?`, id).Scan(&u.username, &u.disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, credential FROM passkeys WHERE user_id = ? ORDER BY created_at, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var row, raw string
		if err := rows.Scan(&row, &raw); err != nil {
			return nil, err
		}
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		u.rows, u.credentials = append(u.rows, row), append(u.credentials, c)
	}
	return u, rows.Err()
}

func (s *Service) BeginPasskeyLogin(ip string) (string, json.RawMessage, error) {
	if s.webauthn == nil {
		return "", nil, ErrNoPasskeys
	}
	if err := s.limits.Allow("passkey-begin|ip|"+network(ip), passkeyRule); err != nil {
		return "", nil, err
	}
	options, data, err := s.webauthn.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return "", nil, err
	}
	raw, err := json.Marshal(options.Response)
	return s.challenges.put(data, ""), raw, err
}

func (s *Service) FinishPasskeyLogin(ctx context.Context, challengeID string, credential []byte, c Client) (Grant, error) {
	if s.webauthn == nil {
		return Grant{}, ErrNoPasskeys
	}
	key := "passkey-finish|ip|" + network(c.IP)
	if err := s.limits.Allow(key, finishRule); err != nil {
		return Grant{}, err
	}
	data, ok := s.challenges.take(challengeID, "")
	response, err := protocol.ParseCredentialRequestResponseBytes(credential)
	if !ok || err != nil {
		return Grant{}, s.loginFailed(ctx, "", "passkey_failed", c.IP)
	}
	var user *passkeyUser
	var loadErr error
	_, updated, err := s.webauthn.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		found, err := loadPasskeyUser(ctx, s.db.Read(), hex.EncodeToString(handle))
		if err != nil {
			loadErr = err
			return nil, err
		}
		user = found
		return found, nil
	}, data, response)
	if loadErr != nil && !errors.Is(loadErr, ErrUnauthorized) {
		return Grant{}, loadErr
	}
	if err != nil || user.disabled {
		var id string
		if user != nil {
			id = user.id
		}
		return Grant{}, s.loginFailed(ctx, id, "passkey_failed", c.IP)
	}
	var g Grant
	cloned := false
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		current, err := loadPasskeyUser(ctx, tx, user.id)
		if err != nil {
			return err
		}
		row, stored, ok := current.row(updated.ID)
		if !ok || current.disabled {
			return ErrUnauthorized
		}
		// The library compared against an older read, so the counter is checked again here.
		count, last := response.Response.AuthenticatorData.Counter, stored.Authenticator.SignCount
		if count <= last && (count != 0 || last != 0) {
			cloned = true
			return ErrUnauthorized
		}
		raw, err := json.Marshal(updated)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?`,
			string(raw), time.Now().UnixMilli(), row); err != nil {
			return err
		}
		g, err = loginTx(ctx, tx, user.id, "passkey_login", c)
		return err
	})
	if cloned {
		return Grant{}, s.loginFailed(ctx, user.id, "passkey_clone_suspected", c.IP)
	}
	if err != nil {
		return Grant{}, err
	}
	s.limits.refund(key)
	return g, nil
}

func (s *Service) BeginPasskeyRegistration(ctx context.Context, p identity.Principal, authKey []byte, ip string) (string, json.RawMessage, error) {
	if s.webauthn == nil {
		return "", nil, ErrNoPasskeys
	}
	if _, err := s.ProvePassword(ctx, p, authKey, ip); err != nil {
		return "", nil, err
	}
	user, err := loadPasskeyUser(ctx, s.db.Read(), p.UserID)
	if err != nil {
		return "", nil, err
	}
	// Refused before the browser creates a passkey that could not be stored.
	if len(user.credentials) >= maxPasskeys {
		return "", nil, ErrTooManyPasskeys
	}
	var exclude []protocol.CredentialDescriptor
	for _, c := range user.credentials {
		exclude = append(exclude, c.Descriptor())
	}
	options, data, err := s.webauthn.BeginRegistration(user, webauthn.WithExclusions(exclude))
	if err != nil {
		return "", nil, err
	}
	raw, err := json.Marshal(options.Response)
	return s.challenges.put(data, p.SessionID), raw, err
}

type Passkey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt *int64 `json:"last_used_at"`
}

func (s *Service) FinishPasskeyRegistration(ctx context.Context, p identity.Principal, challengeID, name string, credential []byte, ip string) (Passkey, error) {
	if s.webauthn == nil {
		return Passkey{}, ErrNoPasskeys
	}
	data, ok := s.challenges.take(challengeID, p.SessionID)
	if !ok {
		return Passkey{}, ErrPasskey
	}
	response, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return Passkey{}, ErrPasskey
	}
	created, err := s.webauthn.CreateCredential(&passkeyUser{id: p.UserID, username: p.Username}, data, response)
	if err != nil {
		return Passkey{}, ErrPasskey
	}
	raw, err := json.Marshal(created)
	if err != nil {
		return Passkey{}, err
	}
	out := Passkey{ID: newID(), Name: name, CreatedAt: time.Now().UnixMilli()}
	return out, s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, p); err != nil {
			return err
		}
		user, err := loadPasskeyUser(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		if _, _, exists := user.row(created.ID); exists {
			return ErrPasskeyExists
		}
		if len(user.credentials) >= maxPasskeys {
			return ErrTooManyPasskeys
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO passkeys (id, user_id, name, credential, created_at) VALUES (?, ?, ?, ?, ?)`,
			out.ID, p.UserID, name, string(raw), out.CreatedAt); err != nil {
			return err
		}
		return recordTx(ctx, tx, p.UserID, "passkey_added", ip, out.ID)
	})
}

func (s *Service) Passkeys(ctx context.Context, userID string) ([]Passkey, error) {
	rows, err := s.db.Read().QueryContext(ctx, `SELECT id, name, created_at, last_used_at FROM passkeys WHERE user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		var k Passkey
		if err := rows.Scan(&k.ID, &k.Name, &k.CreatedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Service) RemovePasskey(ctx context.Context, p identity.Principal, id, ip string) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, p); err != nil {
			return err
		}
		if err := deleteOwned(ctx, tx, `DELETE FROM passkeys WHERE id = ? AND user_id = ?`, id, p.UserID); err != nil {
			return err
		}
		return recordTx(ctx, tx, p.UserID, "passkey_removed", ip, id)
	})
}
