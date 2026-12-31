// Package users stores accounts and their sealed vault material.
package users

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

var (
	ErrNotFound      = errors.New("user not found")
	ErrUsernameTaken = errors.New("username is already taken")
	ErrIDTaken       = errors.New("user ID is already in use")
	ErrVersion       = errors.New("the vault key was rotated; reload and try again")
)

type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type User struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	Role       string `json:"role"`
	QuotaBytes int64  `json:"quota_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
	TrashDays  int64  `json:"trash_days"`
	// TrashNeverAllowed tells whether TrashDays may be 0.
	TrashNeverAllowed bool `json:"trash_never_allowed"`
	// Deletion is set while the account waits for its deletion.
	Deletion *Deletion `json:"deletion"`
}

type Deletion struct {
	ScheduledBy string `json:"scheduled_by"`
	ScheduledAt int64  `json:"scheduled_at"`
	DueAt       int64  `json:"due_at"`
}

func FindDeletion(ctx context.Context, q Querier, userID string) (*Deletion, error) {
	var d Deletion
	err := q.QueryRowContext(ctx, `SELECT scheduled_by_name, scheduled_at, due_at FROM account_deletions
		WHERE user_id = ? AND cancelled_at IS NULL AND finished_at IS NULL`, userID).Scan(&d.ScheduledBy, &d.ScheduledAt, &d.DueAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

func Get(ctx context.Context, q Querier, id string) (User, error) {
	u := User{ID: id}
	err := q.QueryRowContext(ctx, `SELECT username, role, quota_bytes, used_bytes, trash_days,
		coalesce((SELECT json_extract(value, '$.trash_never_allowed') FROM settings WHERE key = 'settings'), 1)
		FROM users WHERE id = ?`, id).Scan(&u.Username, &u.Role, &u.QuotaBytes, &u.UsedBytes, &u.TrashDays, &u.TrashNeverAllowed)
	if err != nil {
		return u, notFound(err)
	}
	discount, err := TrashDiscount(ctx, q, id)
	if err != nil {
		return u, err
	}
	u.UsedBytes -= discount
	u.Deletion, err = FindDeletion(ctx, q, id)
	return u, err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

type KDF struct {
	Alg  string `json:"alg"`
	M    int64  `json:"m"`
	T    int64  `json:"t"`
	P    int64  `json:"p"`
	Salt []byte `json:"salt"`
}

func DefaultKDF(salt []byte) KDF {
	return KDF{Alg: "argon2id", M: 65536, T: 3, P: 1, Salt: salt}
}

// Limits match the ones clients enforce.
func (k KDF) Validate() error {
	if k.Alg != "argon2id" || k.M < 65536 || k.M > 262144 || k.T < 3 || k.T > 10 || k.P < 1 || k.P > 4 || len(k.Salt) != 16 {
		return errors.New("kdf parameters are outside the allowed range")
	}
	return nil
}

func (k KDF) Equal(o KDF) bool {
	return k.Alg == o.Alg && k.M == o.M && k.T == o.T && k.P == o.P && bytes.Equal(k.Salt, o.Salt)
}

func (k KDF) encode() (string, error) {
	raw, err := json.Marshal(k)
	return string(raw), err
}

// NormalizeUsername lowercases ASCII letters only.
func NormalizeUsername(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, name)
}

func ValidUsername(name string) bool {
	if len(name) < 3 || len(name) > 32 {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
	})
}

// Password is everything that changes together with the password.
type Password struct {
	KDF      KDF
	AuthHash string
	Envelope []byte
}

// Recovery is everything that changes together with the recovery key.
type Recovery struct {
	Hash     []byte
	Envelope []byte
}

// Internal row; never send it to a client whole.
type Account struct {
	ID               string
	Username         string
	Role             string
	Disabled         bool
	QuotaBytes       int64
	VaultVersion     int64
	Password         Password
	Recovery         Recovery
	AccountPublicKey []byte
	AccountPrivate   []byte
	TOTPSecret       []byte // nil while two-factor sign-in is off
}

func find(ctx context.Context, q Querier, column, value string) (Account, error) {
	var a Account
	var kdf string
	err := q.QueryRowContext(ctx, `SELECT id, username, role, disabled, quota_bytes, vault_version, kdf, auth_hash,
		vault_password_envelope, recovery_hash, vault_recovery_envelope, account_public_key, account_private_envelope, totp_secret
		FROM users WHERE `+column+` = ?`, value).Scan(&a.ID, &a.Username, &a.Role, &a.Disabled, &a.QuotaBytes, &a.VaultVersion,
		&kdf, &a.Password.AuthHash, &a.Password.Envelope, &a.Recovery.Hash, &a.Recovery.Envelope, &a.AccountPublicKey, &a.AccountPrivate, &a.TOTPSecret)
	if err != nil {
		return Account{}, notFound(err)
	}
	if err := json.Unmarshal([]byte(kdf), &a.Password.KDF); err != nil {
		return Account{}, fmt.Errorf("decode kdf: %w", err)
	}
	return a, nil
}

func ByID(ctx context.Context, q Querier, id string) (Account, error) {
	return find(ctx, q, "id", id)
}

// ByUsername expects a normalized username.
func ByUsername(ctx context.Context, q Querier, username string) (Account, error) {
	return find(ctx, q, "username", username)
}

func Any(ctx context.Context, q Querier) (bool, error) {
	var any bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&any)
	return any, err
}

func Create(ctx context.Context, tx *sql.Tx, a Account) error {
	for _, c := range []struct {
		source, value string
		taken         error
	}{
		{`users WHERE username`, a.Username, ErrUsernameTaken}, {`users WHERE id`, a.ID, ErrIDTaken},
		// The events of a deleted user must not appear in another account.
		{`account_deletions WHERE user_id`, a.ID, ErrIDTaken},
	} {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+c.source+` = ?)`, c.value).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return c.taken
		}
	}
	kdf, err := a.Password.KDF.encode()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO users (id, username, role, quota_bytes, kdf, auth_hash, recovery_hash, vault_version,
		vault_password_envelope, vault_recovery_envelope, account_public_key, account_private_envelope, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, a.ID, a.Username, a.Role, a.QuotaBytes, kdf, a.Password.AuthHash, a.Recovery.Hash,
		a.VaultVersion, a.Password.Envelope, a.Recovery.Envelope, a.AccountPublicKey, a.AccountPrivate, time.Now().UnixMilli())
	return err
}

// Must run in the transaction that stores data sealed under the version.
func CheckVersion(ctx context.Context, tx *sql.Tx, userID string, version int64) error {
	var current int64
	if err := tx.QueryRowContext(ctx, `SELECT vault_version FROM users WHERE id = ?`, userID).Scan(&current); err != nil {
		return notFound(err)
	}
	if current != version {
		return ErrVersion
	}
	return nil
}

func SetPassword(ctx context.Context, tx *sql.Tx, userID string, p Password) error {
	kdf, err := p.KDF.encode()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET kdf = ?, auth_hash = ?, vault_password_envelope = ? WHERE id = ?`,
		kdf, p.AuthHash, p.Envelope, userID)
	return err
}

// SetRecovery also ends recoveries that were started with the previous recovery key.
func SetRecovery(ctx context.Context, tx *sql.Tx, userID string, r Recovery) error {
	if _, err := tx.ExecContext(ctx, `UPDATE users SET recovery_hash = ?, vault_recovery_envelope = ? WHERE id = ?`,
		r.Hash, r.Envelope, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM recovery_tokens WHERE user_id = ?`, userID)
	return err
}
