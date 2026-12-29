package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"pavilion/server/internal/identity"
	"pavilion/server/internal/users"
)

const (
	// TOTPSecretLen is the length that RFC 4226 recommends.
	TOTPSecretLen = 20

	totpPeriod = 30 // seconds
	totpDrift  = 1  // accepted steps before and after the current one
)

var (
	ErrTOTPRequired = errors.New("enter the code from your authenticator app")
	ErrTOTPInvalid  = errors.New("the authenticator code is wrong or was already used")
	ErrTOTPEnabled  = errors.New("two-factor sign-in is already on")
	ErrTOTPDisabled = errors.New("two-factor sign-in is already off")
)

// totpCode implements RFC 6238 with the parameters that every authenticator app supports.
func totpCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(step)))
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:])&0x7fffffff)%1_000_000)
}

// matchTOTP returns the time step that the code belongs to.
func matchTOTP(secret []byte, code string, now time.Time) (step int64, ok bool) {
	current := now.Unix() / totpPeriod
	for candidate := current - totpDrift; candidate <= current+totpDrift; candidate++ {
		if equal([]byte(totpCode(secret, candidate)), []byte(code)) {
			step, ok = candidate, true
		}
	}
	return step, ok
}

// checkTOTP verifies the second factor after the password; a trusted device has its own counter.
func (s *Service) checkTOTP(ctx context.Context, account users.Account, code, trustedDevice, ip string) (int64, error) {
	if code == "" {
		return 0, ErrTOTPRequired
	}
	succeeded, err := s.beginOwn("totp|"+account.ID+"|"+trustedDevice, totpRule)
	if err != nil {
		return 0, err
	}
	step, ok := matchTOTP(account.TOTPSecret, code, time.Now())
	if !ok {
		if err := s.record(ctx, account.ID, "totp_failed", ip); err != nil {
			return 0, err
		}
		return 0, ErrTOTPInvalid
	}
	succeeded()
	return step, nil
}

// useTOTPStep makes sure that a code signs in only once.
func useTOTPStep(ctx context.Context, tx *sql.Tx, userID string, step int64) error {
	return updateOne(ctx, tx, ErrTOTPInvalid, `UPDATE users SET totp_last_step = ?1 WHERE id = ?2 AND totp_last_step < ?1`, step, userID)
}

func (s *Service) TOTPEnabled(ctx context.Context, userID string) (enabled bool, err error) {
	err = s.db.Read().QueryRowContext(ctx, `SELECT totp_secret IS NOT NULL FROM users WHERE id = ?`, userID).Scan(&enabled)
	return enabled, err
}

// EnableTOTP needs a code of the new secret, so that nobody is locked out by an app that was not set up.
func (s *Service) EnableTOTP(ctx context.Context, p identity.Principal, authKey, secret []byte, code, ip string) error {
	proof, err := s.ProvePassword(ctx, p, authKey, ip)
	if err != nil {
		return err
	}
	step, ok := matchTOTP(secret, code, time.Now())
	if !ok {
		return ErrTOTPInvalid
	}
	return s.proven(ctx, p, proof, func(tx *sql.Tx) error {
		if err := updateOne(ctx, tx, ErrTOTPEnabled, `UPDATE users SET totp_secret = ?, totp_last_step = ? WHERE id = ? AND totp_secret IS NULL`,
			secret, step, p.UserID); err != nil {
			return err
		}
		return recordTx(ctx, tx, p.UserID, "totp_enabled", ip, "")
	})
}

func (s *Service) DisableTOTP(ctx context.Context, p identity.Principal, authKey []byte, ip string) error {
	proof, err := s.ProvePassword(ctx, p, authKey, ip)
	if err != nil {
		return err
	}
	return s.proven(ctx, p, proof, func(tx *sql.Tx) error {
		if err := updateOne(ctx, tx, ErrTOTPDisabled, `UPDATE users SET totp_secret = NULL WHERE id = ? AND totp_secret IS NOT NULL`, p.UserID); err != nil {
			return err
		}
		return recordTx(ctx, tx, p.UserID, "totp_disabled", ip, "")
	})
}

// updateOne returns missed when the statement changes no row.
func updateOne(ctx context.Context, tx *sql.Tx, missed error, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return missed
	}
	return nil
}
