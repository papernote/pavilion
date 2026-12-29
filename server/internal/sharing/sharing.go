// Package sharing gives other users and public links read access to files and folders.
package sharing

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/storage"
)

const (
	TypeUser = "user"
	TypeLink = "link"

	// MaxItems bounds the files and folders of one share.
	MaxItems = 2000

	day = int64(24 * time.Hour / time.Millisecond)
	// clockSkew tolerates clients that compute the longest allowed expiry with their own clock.
	clockSkew = int64(5 * time.Minute / time.Millisecond)
)

var (
	errNotFound = files.Errorf(files.NotFound, "share not found")
	errGone     = files.Errorf(files.Gone, "this link is no longer available")
)

type Service struct {
	db       *database.DB
	store    *storage.Store
	settings *admin.SettingsStore
	log      *slog.Logger
}

func NewService(db *database.DB, store *storage.Store, settings *admin.SettingsStore, log *slog.Logger) *Service {
	return &Service{db: db, store: store, settings: settings, log: log}
}

type User struct {
	ID        string
	Username  string
	PublicKey []byte
}

// Item is a file or folder of a share with its node key, sealed under the key of the share.
type Item struct {
	NodeID      string
	KeyEnvelope []byte
}

type New struct {
	ID          string
	Type        string
	RecipientID *string
	Envelope    []byte
	ExpiresAt   *int64
	Items       []Item
}

// Share is the owner's view.
type Share struct {
	ID            string
	Type          string
	RecipientID   *string
	RecipientName *string
	Envelope      []byte
	CreatedAt     int64
	ExpiresAt     *int64
	// Roots are the items whose folder is not part of the share.
	Roots     []string
	ItemCount int64
}

// ReceivedItem is a file or folder as a recipient sees it; ParentID is set only within the share.
type ReceivedItem struct {
	NodeID       string
	ParentID     *string
	Kind         string
	KeyEnvelope  []byte
	MetaEnvelope []byte
	Content      *files.Content
}

// Received is what a recipient or a public link gives access to.
type Received struct {
	ID        string
	Owner     User
	Envelope  []byte
	CreatedAt int64
	ExpiresAt *int64
}

// Receiver takes shares one item at a time, so that memory does not depend on their size.
type Receiver interface {
	Begin(Received) error
	Item(ReceivedItem) error
	End(fileCount int64) error
}

// Lookup finds an enabled user to share with.
func (s *Service) Lookup(ctx context.Context, username string) (User, error) {
	var u User
	err := s.db.Read().QueryRowContext(ctx, `SELECT id, username, account_public_key FROM users WHERE username = ? AND disabled = 0`,
		username).Scan(&u.ID, &u.Username, &u.PublicKey)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, files.Errorf(files.NotFound, "user not found")
	}
	return u, err
}

const selectShare = `SELECT s.id, s.type, s.recipient_id, s.envelope, s.expires_at, u.username, s.created_at
	FROM shares s LEFT JOIN users u ON u.id = s.recipient_id `

func scanShare(row interface{ Scan(...any) error }) (Share, error) {
	var s Share
	err := row.Scan(&s.ID, &s.Type, &s.RecipientID, &s.Envelope, &s.ExpiresAt, &s.RecipientName, &s.CreatedAt)
	return s, err
}

func (s *Service) List(ctx context.Context, userID string) ([]Share, error) {
	return s.list(ctx, s.db.Read(), `s.owner_id = ?`, userID)
}

func (s *Service) list(ctx context.Context, q files.Querier, condition string, args ...any) ([]Share, error) {
	rows, err := q.QueryContext(ctx, selectShare+`WHERE `+condition+` ORDER BY s.created_at DESC, s.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Share
	byID := map[string]int{}
	for rows.Next() {
		share, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		byID[share.ID] = len(out)
		out = append(out, share)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	items, err := q.QueryContext(ctx, `SELECT s.id, i.node_id, `+parentInShare+` IS NULL
		FROM shares s CROSS JOIN share_items i ON i.share_id = s.id CROSS JOIN nodes n ON n.id = i.node_id
		WHERE `+condition+` ORDER BY s.id, i.node_id`, args...)
	if err != nil {
		return nil, err
	}
	defer items.Close()
	for items.Next() {
		var id, node string
		var root bool
		if err := items.Scan(&id, &node, &root); err != nil {
			return nil, err
		}
		if index, ok := byID[id]; ok {
			out[index].ItemCount++
			if root {
				out[index].Roots = append(out[index].Roots, node)
			}
		}
	}
	return out, items.Err()
}

func (s *Service) Create(ctx context.Context, actor files.Actor, n New) (Share, error) {
	var out Share
	err := files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		existing, err := scanShare(tx.QueryRowContext(ctx, selectShare+`WHERE s.id = ? AND s.owner_id = ?`, n.ID, actor.UserID))
		if err == nil {
			same, err := sameShare(ctx, tx, existing, n)
			if err != nil {
				return err
			}
			if !same {
				return files.ErrIDInUse
			}
			out, err = s.load(ctx, tx, n.ID)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM shares WHERE id = ?)`, n.ID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return files.ErrIDInUse
		}
		size := files.NodeSize(n.Envelope)
		for _, item := range n.Items {
			if _, err := files.LoadLive(ctx, tx, actor.UserID, item.NodeID); err != nil {
				return err
			}
			size += files.ShareItemOverhead + int64(len(item.KeyEnvelope))
		}
		now := time.Now().UnixMilli()
		if n.ExpiresAt != nil && *n.ExpiresAt <= now {
			return files.Errorf(files.Invalid, "expires_at must be in the future")
		}
		if n.Type == TypeUser {
			err = checkRecipient(ctx, tx, actor.UserID, *n.RecipientID)
		} else {
			err = s.checkLinkPolicy(ctx, tx, n.ExpiresAt, now)
		}
		if err != nil {
			return err
		}
		if err := files.CheckQuota(ctx, tx, actor.UserID, size, 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO shares (id, owner_id, type, recipient_id, envelope, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, n.ID, actor.UserID, n.Type, n.RecipientID, n.Envelope, now, n.ExpiresAt); err != nil {
			return err
		}
		for _, item := range n.Items {
			if _, err := tx.ExecContext(ctx, `INSERT INTO share_items (share_id, node_id, owner_id, key_envelope) VALUES (?, ?, ?, ?)`,
				n.ID, item.NodeID, actor.UserID, item.KeyEnvelope); err != nil {
				return err
			}
		}
		if out, err = s.load(ctx, tx, n.ID); err != nil {
			return err
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "share_created", IP: actor.IP,
			Detail: fmt.Sprintf("%s share %s with %d items", n.Type, n.ID, len(n.Items))})
	})
	return out, err
}

func (s *Service) load(ctx context.Context, tx *sql.Tx, id string) (Share, error) {
	list, err := s.list(ctx, tx, `s.id = ?`, id)
	if err != nil {
		return Share{}, err
	}
	if len(list) == 0 {
		return Share{}, errNotFound
	}
	return list[0], nil
}

// sameShare recognizes a repeated request.
func sameShare(ctx context.Context, tx *sql.Tx, existing Share, n New) (bool, error) {
	if existing.Type != n.Type || !files.SameParent(existing.RecipientID, n.RecipientID) ||
		!bytes.Equal(existing.Envelope, n.Envelope) || !sameTime(existing.ExpiresAt, n.ExpiresAt) {
		return false, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT node_id, key_envelope FROM share_items WHERE share_id = ?`, n.ID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	stored := map[string][]byte{}
	for rows.Next() {
		var node string
		var envelope []byte
		if err := rows.Scan(&node, &envelope); err != nil {
			return false, err
		}
		stored[node] = envelope
	}
	if err := rows.Err(); err != nil || len(stored) != len(n.Items) {
		return false, err
	}
	for _, item := range n.Items {
		if !bytes.Equal(stored[item.NodeID], item.KeyEnvelope) {
			return false, nil
		}
	}
	return true, nil
}

func sameTime(a, b *int64) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func checkRecipient(ctx context.Context, tx *sql.Tx, ownerID, recipientID string) error {
	if recipientID == ownerID {
		return files.Errorf(files.Invalid, "you cannot share with yourself")
	}
	var enabled bool
	err := tx.QueryRowContext(ctx, `SELECT disabled = 0 FROM users WHERE id = ?`, recipientID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !enabled {
		return files.Errorf(files.NotFound, "user not found")
	}
	return err
}

func (s *Service) checkLinkPolicy(ctx context.Context, tx *sql.Tx, expiresAt *int64, now int64) error {
	settings, err := s.settings.GetTx(ctx, tx)
	if err != nil {
		return err
	}
	if !settings.PublicLinksEnabled {
		return files.Errorf(files.Forbidden, "public links are disabled")
	}
	if latest, limited := latestExpiry(settings, now); limited && (expiresAt == nil || *expiresAt > latest) {
		return files.Errorf(files.Invalid, "expires_at is missing or later than this server allows")
	}
	return nil
}

func latestExpiry(settings admin.Settings, createdAt int64) (int64, bool) {
	days := settings.MaxLinkTTLDays
	if days <= 0 || days > math.MaxInt64/day/2 {
		return 0, false
	}
	return createdAt + days*day + clockSkew, true
}

// Delete lets the owner revoke a share or the recipient remove it.
func (s *Service) Delete(ctx context.Context, actor files.Actor, id string) error {
	return files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		var owner, kind string
		err := tx.QueryRowContext(ctx, `DELETE FROM shares WHERE id = ?1 AND (owner_id = ?2 OR recipient_id = ?2)
			RETURNING owner_id, type`, id, actor.UserID).Scan(&owner, &kind)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		event := "share_revoked"
		if owner != actor.UserID {
			event = "share_removed"
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: event, IP: actor.IP,
			Detail: kind + " share " + id})
	})
}

// parentInShare is the parent of node n if it belongs to the share of item i too; other folders of the owner stay unknown.
const parentInShare = `(SELECT p.node_id FROM share_items p WHERE p.share_id = i.share_id AND p.node_id = n.parent_id)`

// selectReceived finds unexpired shares of enabled owners; ?1 is the current time.
const selectReceived = `SELECT s.id, o.id, o.username, o.account_public_key, s.envelope, s.created_at, s.expires_at
	FROM shares s CROSS JOIN users o ON o.id = s.owner_id AND o.disabled = 0
	WHERE (s.expires_at IS NULL OR s.expires_at > ?1) `

// selectItems follows the primary key, so that SQLite does not sort the envelopes; ?3 selects one node or is empty.
const selectItems = `SELECT n.id, ` + parentInShare + `, n.kind, i.key_envelope, n.meta_envelope,
	c.id, c.encrypted_size, c.chunk_size, c.chunk_count, n.content_key_envelope, n.manifest_envelope
	FROM share_items i
	CROSS JOIN nodes n ON n.id = i.node_id AND n.user_id = ?2
	LEFT JOIN contents c ON c.id = n.content_id
	WHERE i.share_id = ?1 AND (?3 = '' OR i.node_id = ?3)
	AND NOT EXISTS (
		WITH RECURSIVE path(parent_id, trashed_at) AS (
			SELECT n.parent_id, n.trashed_at
			UNION ALL
			SELECT p.parent_id, p.trashed_at FROM path CROSS JOIN nodes p ON p.id = path.parent_id
		) SELECT 1 FROM path WHERE trashed_at IS NOT NULL
	) ORDER BY i.node_id`

// request selects shares and what of them is passed on.
type request struct {
	condition string
	args      []any
	// rootsOnly passes only the top level on and counts the rest.
	rootsOnly bool
	// nodeID limits the items to one node.
	nodeID string
}

// receive reads one snapshot and reports whether anything was found; shares without a visible item are left out.
func (s *Service) receive(ctx context.Context, db *sql.DB, req request, to Receiver) (found bool, err error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	shares, err := selectShares(ctx, tx, req)
	if err != nil {
		return false, err
	}
	for _, r := range shares {
		any, err := receiveItems(ctx, tx, r, req, to)
		if err != nil {
			return false, err
		}
		found = found || any
	}
	return found, nil
}

func selectShares(ctx context.Context, tx *sql.Tx, req request) ([]Received, error) {
	rows, err := tx.QueryContext(ctx, selectReceived+req.condition+` ORDER BY s.created_at DESC, s.id`,
		append([]any{time.Now().UnixMilli()}, req.args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Received
	for rows.Next() {
		var r Received
		if err := rows.Scan(&r.ID, &r.Owner.ID, &r.Owner.Username, &r.Owner.PublicKey, &r.Envelope, &r.CreatedAt, &r.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func receiveItems(ctx context.Context, tx *sql.Tx, r Received, req request, to Receiver) (found bool, err error) {
	rows, err := tx.QueryContext(ctx, selectItems, r.ID, r.Owner.ID, req.nodeID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var fileCount int64
	for rows.Next() {
		var (
			item               ReceivedItem
			contentID          sql.NullString
			size, chunk, count sql.NullInt64
			key, manifest      []byte
		)
		if err := rows.Scan(&item.NodeID, &item.ParentID, &item.Kind, &item.KeyEnvelope, &item.MetaEnvelope,
			&contentID, &size, &chunk, &count, &key, &manifest); err != nil {
			return false, err
		}
		if contentID.Valid {
			item.Content = &files.Content{
				ID:               contentID.String,
				Layout:           files.Layout{EncryptedSize: size.Int64, ChunkSize: chunk.Int64, ChunkCount: count.Int64},
				KeyEnvelope:      key,
				ManifestEnvelope: manifest,
			}
		}
		if !found {
			if err := to.Begin(r); err != nil {
				return false, err
			}
			found = true
		}
		if item.Kind == files.KindFile {
			fileCount++
		}
		if !req.rootsOnly || item.ParentID == nil {
			if err := to.Item(item); err != nil {
				return false, err
			}
		}
	}
	if err := rows.Err(); err != nil || !found {
		return false, err
	}
	return true, to.End(fileCount)
}

// Incoming passes on what other users share with the user, with only the top level of each share.
func (s *Service) Incoming(ctx context.Context, userID string, to Receiver) error {
	_, err := s.receive(ctx, s.db.Bulk(), request{
		condition: `AND s.type = 'user' AND s.recipient_id = ?2`, args: []any{userID}, rootsOnly: true,
	}, to)
	return err
}

// Items passes on a user share with everything in it.
func (s *Service) Items(ctx context.Context, userID, id string, to Receiver) error {
	return s.items(ctx, s.db.Bulk(), userID, id, "", to)
}

func (s *Service) items(ctx context.Context, db *sql.DB, userID, id, nodeID string, to Receiver) error {
	found, err := s.receive(ctx, db, request{
		condition: `AND s.type = 'user' AND s.id = ?2 AND s.recipient_id = ?3`, args: []any{id, userID}, nodeID: nodeID,
	}, to)
	if err == nil && !found {
		return errNotFound
	}
	return err
}

// Public passes on a link share, applying the current link policy to old links too.
func (s *Service) Public(ctx context.Context, id string, to Receiver) error {
	return s.public(ctx, s.db.Bulk(), id, "", to)
}

func (s *Service) public(ctx context.Context, db *sql.DB, id, nodeID string, to Receiver) error {
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return err
	}
	if !settings.PublicLinksEnabled {
		return errGone
	}
	found, err := s.receive(ctx, db, request{
		condition: `AND s.type = 'link' AND s.id = ?2`, args: []any{id}, nodeID: nodeID,
	}, linkReceiver{to, settings})
	if err == nil && !found {
		return errGone
	}
	return err
}

// linkReceiver refuses links that the current policy no longer allows.
type linkReceiver struct {
	Receiver
	settings admin.Settings
}

func (l linkReceiver) Begin(r Received) error {
	if latest, limited := latestExpiry(l.settings, r.CreatedAt); limited {
		if latest <= time.Now().UnixMilli() {
			return errGone
		}
		if r.ExpiresAt == nil || *r.ExpiresAt > latest {
			r.ExpiresAt = &latest
		}
	}
	return l.Receiver.Begin(r)
}

// Chunk names a record of a shared file.
type Chunk struct {
	ShareID, NodeID, ContentID string
	Index                      int64
}

// OpenChunk opens a record for the recipient of a user share.
func (s *Service) OpenChunk(ctx context.Context, userID string, c Chunk) (*os.File, int64, error) {
	return s.open(ctx, c, func(ctx context.Context, to Receiver) error {
		return s.items(ctx, s.db.Read(), userID, c.ShareID, c.NodeID, to)
	})
}

// OpenPublicChunk opens a record for anyone who knows the link.
func (s *Service) OpenPublicChunk(ctx context.Context, c Chunk) (*os.File, int64, error) {
	return s.open(ctx, c, func(ctx context.Context, to Receiver) error {
		return s.public(ctx, s.db.Read(), c.ShareID, c.NodeID, to)
	})
}

func (s *Service) open(ctx context.Context, c Chunk, find func(context.Context, Receiver) error) (*os.File, int64, error) {
	return files.OpenChunk(ctx, s.store, s.log, c.Index, func(ctx context.Context) (files.Content, error) {
		var found contentReceiver
		if err := find(ctx, &found); err != nil {
			return files.Content{}, err
		}
		if found.content == nil || found.content.ID != c.ContentID {
			return files.Content{}, files.Errorf(files.NotFound, "content not found or replaced")
		}
		return *found.content, nil
	})
}

// contentReceiver keeps the content of a request for one node.
type contentReceiver struct{ content *files.Content }

func (c *contentReceiver) Begin(Received) error { return nil }

func (c *contentReceiver) Item(item ReceivedItem) error {
	c.content = item.Content
	return nil
}

func (c *contentReceiver) End(int64) error { return nil }
