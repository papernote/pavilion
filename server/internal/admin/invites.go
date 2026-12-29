package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
)

type Invite struct {
	ID        string  `json:"id"`
	CreatedBy string  `json:"created_by"`
	CreatedAt int64   `json:"created_at"`
	ExpiresAt *int64  `json:"expires_at"`
	UsedBy    *string `json:"used_by"`
}

type Invites struct {
	db *database.DB
}

func NewInvites(db *database.DB) *Invites { return &Invites{db: db} }

// Create returns the invite and its code, which cannot be read again.
func (i *Invites) Create(ctx context.Context, creator identity.Principal, expiresAt *int64, ip string) (Invite, string, error) {
	if err := checkExpiry(expiresAt); err != nil {
		return Invite{}, "", err
	}
	code := rand.Text()
	hash := sha256.Sum256([]byte(code))
	inv := Invite{ID: newID(), CreatedBy: creator.Username, CreatedAt: time.Now().UnixMilli(), ExpiresAt: expiresAt}
	err := i.db.Write(ctx, func(tx *sql.Tx) error {
		if err := recheckAdmin(ctx, tx, creator); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO invites (id, code_hash, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
			inv.ID, hash[:], creator.UserID, inv.CreatedAt, expiresAt); err != nil {
			return err
		}
		return RecordTx(ctx, tx, Event{UserID: creator.UserID, Type: "invite_created", IP: ip, Detail: "invite " + inv.ID})
	})
	return inv, code, err
}

// List names the creating and registered users by username.
func (i *Invites) List(ctx context.Context) ([]Invite, error) {
	rows, err := i.db.Read().QueryContext(ctx, `SELECT i.id, c.username, i.created_at, i.expires_at, u.username
		FROM invites i JOIN users c ON c.id = i.created_by LEFT JOIN users u ON u.id = i.used_by
		ORDER BY i.created_at DESC, i.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invite{}
	for rows.Next() {
		var inv Invite
		if err := rows.Scan(&inv.ID, &inv.CreatedBy, &inv.CreatedAt, &inv.ExpiresAt, &inv.UsedBy); err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (i *Invites) Delete(ctx context.Context, id string, actor identity.Principal, ip string) error {
	return i.db.Write(ctx, func(tx *sql.Tx) error {
		if err := recheckAdmin(ctx, tx, actor); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM invites WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return RecordTx(ctx, tx, Event{UserID: actor.UserID, Type: "invite_deleted", IP: ip, Detail: "invite " + id})
	})
}
