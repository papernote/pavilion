package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
)

// maxSafeInteger is the largest integer that JavaScript clients read exactly.
const maxSafeInteger = 1<<53 - 1

var ErrLastAdmin = errors.New("the last enabled administrator cannot be demoted or disabled")

// UserPatch holds the changes to a user; nil means unchanged.
type UserPatch struct {
	Disabled   *bool   `json:"disabled"`
	QuotaBytes *int64  `json:"quota_bytes"`
	Role       *string `json:"role"`
}

// ValidName checks a display name of a token or device.
func ValidName(s string) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 100 && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// UpdateUser applies the patch; disabling also ends the user's sessions.
func UpdateUser(ctx context.Context, db *database.DB, id string, p UserPatch, actor identity.Principal, ip string) error {
	if p.Role != nil && *p.Role != "admin" && *p.Role != "user" {
		return InputError("role must be admin or user")
	}
	if p.QuotaBytes != nil && (*p.QuotaBytes < 0 || *p.QuotaBytes > maxSafeInteger) {
		return InputError("quota_bytes is out of range")
	}
	return db.Write(ctx, func(tx *sql.Tx) error {
		if err := recheckAdmin(ctx, tx, actor); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE users SET disabled = coalesce(?, disabled), quota_bytes = coalesce(?, quota_bytes), role = coalesce(?, role)
			WHERE id = ?`, p.Disabled, p.QuotaBytes, p.Role, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return ErrLastAdmin
		}
		if p.Disabled != nil && *p.Disabled {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
				return err
			}
		}
		detail := "user " + id
		if p.Disabled != nil {
			detail += fmt.Sprintf(" disabled=%t", *p.Disabled)
		}
		if p.QuotaBytes != nil {
			detail += fmt.Sprintf(" quota_bytes=%d", *p.QuotaBytes)
		}
		if p.Role != nil {
			detail += " role=" + *p.Role
		}
		return RecordTx(ctx, tx, Event{UserID: actor.UserID, Type: "user_updated", IP: ip, Detail: detail})
	})
}

// recheckAdmin must run first in every transaction that changes something on behalf of an administrator.
func recheckAdmin(ctx context.Context, tx *sql.Tx, p identity.Principal) error {
	if !p.Admin {
		return identity.ErrNotAdmin
	}
	return identity.Recheck(ctx, tx, p)
}
