package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
)

const (
	tokenPrefix      = "pvl"
	tokenSecretBytes = 32
)

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidToken = errors.New("invalid API token")
	ErrTokenBound   = errors.New("the token already has a device")
)

// InputError describes a rejected value and is safe to show to the client.
type InputError string

func (e InputError) Error() string { return string(e) }

type Owner struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type Token struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Scopes     []identity.Scope `json:"scopes"`
	CreatedAt  int64            `json:"created_at"`
	ExpiresAt  *int64           `json:"expires_at"`
	LastUsedAt *int64           `json:"last_used_at"`
	DeviceID   *string          `json:"device_id"`
	User       Owner            `json:"user"`
}

type Tokens struct {
	db *database.DB
}

func NewTokens(db *database.DB) *Tokens { return &Tokens{db: db} }

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func normalizeScopes(in []identity.Scope) ([]identity.Scope, error) {
	for _, s := range in {
		if !slices.Contains(identity.AllScopes, s) {
			return nil, InputError("unknown scope")
		}
	}
	out := []identity.Scope{}
	for _, s := range identity.AllScopes {
		if slices.Contains(in, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

func joinScopes(scopes []identity.Scope) string {
	parts := make([]string, len(scopes))
	for i, s := range scopes {
		parts[i] = string(s)
	}
	return strings.Join(parts, " ")
}

func splitScopes(raw string) []identity.Scope {
	out := []identity.Scope{}
	for s := range strings.FieldsSeq(raw) {
		out = append(out, identity.Scope(s))
	}
	return out
}

func checkExpiry(at *int64) error {
	if at != nil && (*at <= time.Now().UnixMilli() || *at > maxSafeInteger) {
		return InputError("expires_at must be in the future")
	}
	return nil
}

// Create returns the new token and its full bearer value, which cannot be read again.
func (t *Tokens) Create(ctx context.Context, owner identity.Principal, name string, scopes []identity.Scope, expiresAt *int64, ip string) (Token, string, error) {
	name = strings.TrimSpace(name)
	if !ValidName(name) {
		return Token{}, "", InputError("name must have 1 to 100 printable characters")
	}
	scopes, err := normalizeScopes(scopes)
	if err != nil {
		return Token{}, "", err
	}
	if err := checkExpiry(expiresAt); err != nil {
		return Token{}, "", err
	}
	raw := make([]byte, tokenSecretBytes)
	rand.Read(raw)
	secret := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(secret))
	tok := Token{ID: newID(), Name: name, Scopes: scopes, CreatedAt: time.Now().UnixMilli(), ExpiresAt: expiresAt,
		User: Owner{ID: owner.UserID, Username: owner.Username}}
	err = t.db.Write(ctx, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, owner); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO api_tokens (id, user_id, name, secret_hash, scopes, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, tok.ID, owner.UserID, name, hash[:], joinScopes(scopes), tok.CreatedAt, expiresAt); err != nil {
			return err
		}
		return RecordTx(ctx, tx, Event{UserID: owner.UserID, Type: "token_created", IP: ip, Detail: "token " + tok.ID})
	})
	if err != nil {
		return Token{}, "", err
	}
	return tok, tokenPrefix + "_" + tok.ID + "_" + secret, nil
}

// List returns the tokens of one user, or of everyone when userID is empty.
func (t *Tokens) List(ctx context.Context, userID string) ([]Token, error) {
	rows, err := t.db.Read().QueryContext(ctx, `SELECT t.id, t.name, t.scopes, t.created_at, t.expires_at, t.last_used_at, t.device_id, u.id, u.username
		FROM api_tokens t JOIN users u ON u.id = t.user_id
		WHERE ?1 = '' OR t.user_id = ?1 ORDER BY t.created_at DESC, t.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var tok Token
		var scopes string
		if err := rows.Scan(&tok.ID, &tok.Name, &scopes, &tok.CreatedAt, &tok.ExpiresAt, &tok.LastUsedAt, &tok.DeviceID, &tok.User.ID, &tok.User.Username); err != nil {
			return nil, err
		}
		tok.Scopes = splitScopes(scopes)
		out = append(out, tok)
	}
	return out, rows.Err()
}

// Delete removes a token and its device; a non-empty ownerID limits it to that user's tokens.
func (t *Tokens) Delete(ctx context.Context, actor identity.Principal, id, ownerID, ip string) error {
	return t.db.Write(ctx, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, actor); err != nil {
			return err
		}
		var device sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT device_id FROM api_tokens WHERE id = ?1 AND (?2 = '' OR user_id = ?2)`, id, ownerID).Scan(&device)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := deleteToken(ctx, tx, id, device); err != nil {
			return err
		}
		return RecordTx(ctx, tx, Event{UserID: actor.UserID, Type: "token_deleted", IP: ip, Detail: "token " + id})
	})
}

func deleteToken(ctx context.Context, tx *sql.Tx, id string, device sql.NullString) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ?`, id); err != nil {
		return err
	}
	if !device.Valid {
		return nil
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, device.String)
	return err
}

func parseToken(bearer string) (id, secret string, ok bool) {
	// base64url may contain underscores, so only the first two separate fields.
	parts := strings.SplitN(bearer, "_", 3)
	if len(parts) != 3 || parts[0] != tokenPrefix {
		return "", "", false
	}
	return parts[1], parts[2], true
}

// Authenticate returns ErrInvalidToken for every kind of unusable token.
func (t *Tokens) Authenticate(ctx context.Context, bearer string) (identity.Principal, error) {
	id, secret, wellFormed := parseToken(bearer)
	given := sha256.Sum256([]byte(secret))
	var (
		p        identity.Principal
		stored   []byte
		scopes   string
		expires  sql.NullInt64
		disabled bool
		device   sql.NullString
	)
	err := t.db.Read().QueryRowContext(ctx, `SELECT t.secret_hash, t.scopes, t.expires_at, u.id, u.username, u.disabled, t.device_id
		FROM api_tokens t JOIN users u ON u.id = t.user_id WHERE t.id = ?`, id).
		Scan(&stored, &scopes, &expires, &p.UserID, &p.Username, &disabled, &device)
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return identity.Principal{}, err
	}
	if !found {
		stored = make([]byte, sha256.Size)
	}
	match := subtle.ConstantTimeCompare(given[:], stored) == 1
	expired := expires.Valid && expires.Int64 <= time.Now().UnixMilli()
	if !wellFormed || !found || !match || disabled || expired {
		return identity.Principal{}, ErrInvalidToken
	}
	p.TokenID = id
	p.Scopes = splitScopes(scopes)
	p.DeviceID = device.String
	return p, nil
}

// BindTx attaches a device created in the same transaction to a token that has none.
func (t *Tokens) BindTx(ctx context.Context, tx *sql.Tx, tokenID, deviceID string) error {
	res, err := tx.ExecContext(ctx, `UPDATE api_tokens SET device_id = ? WHERE id = ? AND device_id IS NULL`, deviceID, tokenID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return ErrTokenBound
}

// DeviceTx returns the device bound to the token, or "" when there is none.
func (t *Tokens) DeviceTx(ctx context.Context, tx *sql.Tx, tokenID string) (string, error) {
	var device sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT device_id FROM api_tokens WHERE id = ?`, tokenID).Scan(&device)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrInvalidToken
	}
	return device.String, err
}
