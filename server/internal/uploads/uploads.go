// Package uploads receives encrypted chunks and registers finished contents.
package uploads

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

// Lifetime is how long an upload survives without activity.
const Lifetime = 7 * 24 * time.Hour

const (
	// maxOpen bounds empty uploads and the metadata that commits may add beyond the quota.
	maxOpen = 1000
	// maxTransfers bounds chunks that are on disk before their upload accepts them.
	maxTransfers = 8
)

var errNotFound = files.Errorf(files.NotFound, "upload not found")

// Service instances may coexist as long as they share one Store, which holds the locks.
type Service struct {
	db       *database.DB
	store    *storage.Store
	settings *admin.SettingsStore
	log      *slog.Logger
	slots    *files.Slots
}

func NewService(db *database.DB, store *storage.Store, settings *admin.SettingsStore, log *slog.Logger) *Service {
	return &Service{db: db, store: store, settings: settings, log: log, slots: files.NewSlots(maxTransfers)}
}

type New struct {
	ContentID string
	NodeID    string
	ParentID  *string
	files.Layout
}

type Upload struct {
	New
	Received  []int64
	ExpiresAt int64
}

const selectUpload = `SELECT content_id, node_id, parent_id, chunk_size, chunk_count, encrypted_size, expires_at FROM uploads `

func scan(row interface{ Scan(...any) error }) (Upload, error) {
	var u Upload
	err := row.Scan(&u.ContentID, &u.NodeID, &u.ParentID, &u.ChunkSize, &u.ChunkCount, &u.EncryptedSize, &u.ExpiresAt)
	return u, err
}

func load(ctx context.Context, q files.Querier, userID, id string) (Upload, error) {
	u, err := scan(q.QueryRowContext(ctx, selectUpload+`WHERE content_id = ? AND user_id = ? AND expires_at > ?`,
		id, userID, time.Now().UnixMilli()))
	if errors.Is(err, sql.ErrNoRows) {
		return Upload{}, errNotFound
	}
	return u, err
}

// Create reserves quota; repeating it with the same fields returns the existing upload.
func (s *Service) Create(ctx context.Context, p identity.Principal, n New) (Upload, error) {
	if err := n.Validate(); err != nil {
		return Upload{}, err
	}
	userID := p.UserID
	defer s.store.LockContent(n.ContentID)()
	// Before the transaction, because the disk may be slow and a failure must leave no reservation.
	beginErr := s.store.Begin(n.ContentID)
	if beginErr != nil && !errors.Is(beginErr, storage.ErrExists) {
		return Upload{}, fmt.Errorf("create upload directory: %w", beginErr)
	}
	unused := false
	err := files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		existing, err := load(ctx, tx, userID, n.ContentID)
		if err == nil {
			if existing.NodeID != n.NodeID || existing.Layout != n.Layout || !files.SameParent(existing.ParentID, n.ParentID) {
				return files.ErrIDInUse
			}
			return nil
		}
		if !files.Is(err, files.NotFound) {
			return err
		}
		var taken bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM uploads WHERE content_id = ?1)
			OR EXISTS (SELECT 1 FROM contents WHERE id = ?1)`, n.ContentID).Scan(&taken); err != nil {
			return err
		}
		if taken || beginErr != nil {
			return files.ErrIDInUse
		}
		unused = true
		if err := checkTarget(ctx, tx, userID, n); err != nil {
			return err
		}
		if err := s.checkLimits(ctx, tx, userID, n.Layout); err != nil {
			return err
		}
		now := time.Now()
		_, err = tx.ExecContext(ctx, `INSERT INTO uploads (content_id, user_id, node_id, parent_id, chunk_size, chunk_count,
			encrypted_size, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			n.ContentID, userID, n.NodeID, n.ParentID, n.ChunkSize, n.ChunkCount, n.EncryptedSize,
			now.UnixMilli(), now.Add(Lifetime).UnixMilli())
		return err
	})
	if err != nil {
		if unused {
			if err := s.store.Abort(n.ContentID); err != nil {
				s.log.Warn("upload could not be removed yet", "content_id", n.ContentID, "error", err)
			}
		}
		return Upload{}, err
	}
	return s.Get(ctx, userID, n.ContentID)
}

func checkTarget(ctx context.Context, tx *sql.Tx, userID string, n New) error {
	node, found, err := files.FindForCreate(ctx, tx, userID, n.NodeID)
	if files.Is(err, files.Conflict) {
		return files.Errorf(files.NotFound, "file not found")
	}
	if err != nil {
		return err
	}
	if !found {
		if err := files.CheckQuota(ctx, tx, userID, 0, 1); err != nil {
			return err
		}
		return files.CheckParent(ctx, tx, userID, n.ParentID, "")
	}
	if node.Kind != files.KindFile {
		return files.Errorf(files.Conflict, "a folder cannot have content")
	}
	if node.TrashedAt != nil {
		return files.Errorf(files.Conflict, "the file is in the trash")
	}
	return nil
}

func (s *Service) checkLimits(ctx context.Context, tx *sql.Tx, userID string, l files.Layout) error {
	settings, err := s.settings.GetTx(ctx, tx)
	if err != nil {
		return err
	}
	if settings.MaxFileBytes > 0 && l.PlaintextSize() > settings.MaxFileBytes {
		return files.Errorf(files.TooLarge, "the file is larger than this server allows")
	}
	var open int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM uploads WHERE user_id = ?`, userID).Scan(&open); err != nil {
		return err
	}
	if open >= maxOpen {
		return files.Errorf(files.QuotaExceeded, "too many unfinished uploads; finish or cancel some first")
	}
	return files.CheckQuota(ctx, tx, userID, files.ContentOverhead+l.EncryptedSize, 0)
}

func (s *Service) Get(ctx context.Context, userID, id string) (Upload, error) {
	u, err := load(ctx, s.db.Read(), userID, id)
	if err != nil {
		return Upload{}, err
	}
	return s.withReceived(ctx, u)
}

func (s *Service) List(ctx context.Context, userID string) ([]Upload, error) {
	rows, err := s.db.Read().QueryContext(ctx, selectUpload+`WHERE user_id = ? AND expires_at > ? ORDER BY created_at, content_id`,
		userID, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Upload
	for rows.Next() {
		u, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i], err = s.withReceived(ctx, out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) withReceived(ctx context.Context, u Upload) (Upload, error) {
	rows, err := s.db.Read().QueryContext(ctx, `SELECT idx FROM upload_chunks WHERE content_id = ? ORDER BY idx`, u.ContentID)
	if err != nil {
		return Upload{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var i int64
		if err := rows.Scan(&i); err != nil {
			return Upload{}, err
		}
		u.Received = append(u.Received, i)
	}
	return u, rows.Err()
}

// PutChunk stores one record; length is the announced body length, or negative when unknown.
func (s *Service) PutChunk(ctx context.Context, p identity.Principal, id string, index int64, body io.Reader, length int64, sum [sha256.Size]byte) error {
	userID := p.UserID
	release, ok := s.slots.Try(userID)
	if !ok {
		return files.Errorf(files.Busy, "too many chunk uploads at the same time")
	}
	defer release()
	u, err := load(ctx, s.db.Read(), userID, id)
	if err != nil {
		return err
	}
	size, ok := u.RecordSize(index)
	if !ok {
		return files.Errorf(files.Invalid, "chunk index is out of range")
	}
	if length >= 0 && length != size {
		return files.Errorf(files.Invalid, fmt.Sprintf("chunk %d must be %d bytes", index, size))
	}
	source := &trackedReader{r: body}
	staged, err := s.store.Stage(source, size, sum)
	switch {
	case errors.Is(err, storage.ErrSize):
		return files.Errorf(files.Invalid, fmt.Sprintf("chunk %d must be %d bytes", index, size))
	case errors.Is(err, storage.ErrChecksum):
		return files.Errorf(files.Invalid, "chunk does not match X-Chunk-SHA256")
	case source.err != nil:
		return files.Errorf(files.Invalid, "chunk could not be read completely")
	case err != nil:
		return fmt.Errorf("store chunk: %w", err)
	}
	defer staged.Discard()

	// From here a disconnected client must not separate the file from its row.
	ctx = context.WithoutCancel(ctx)
	defer s.store.LockContent(id)()
	// The object may belong to a commit that this database does not know, so it is never replaced.
	moved := s.store.HasObject(id)
	if moved {
		if same, err := s.store.Matches(id, int(index), size, sum); err != nil {
			return fmt.Errorf("compare chunk: %w", err)
		} else if !same {
			// Clients answer this by starting again with a new content ID.
			return errNotFound
		}
	}
	err = files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		if _, err := load(ctx, tx, userID, id); err != nil {
			return err
		}
		// A crash after the rename must not leave the hash of the replaced record.
		_, err := tx.ExecContext(ctx, `DELETE FROM upload_chunks WHERE content_id = ? AND idx = ? AND sha256 <> ?`, id, index, sum[:])
		return err
	})
	if err != nil {
		return err
	}
	if !moved {
		if err := staged.Publish(id, int(index)); errors.Is(err, storage.ErrNotFound) {
			// A restored database may list an upload whose files are gone.
			return errNotFound
		} else if err != nil {
			return fmt.Errorf("publish chunk: %w", err)
		}
	}
	return files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO upload_chunks (content_id, idx, size, sha256) VALUES (?, ?, ?, ?)
			ON CONFLICT (content_id, idx) DO UPDATE SET size = excluded.size, sha256 = excluded.sha256`,
			id, index, size, sum[:]); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE uploads SET expires_at = ? WHERE content_id = ?`,
			time.Now().Add(Lifetime).UnixMilli(), id)
		return err
	})
}

// trackedReader tells a broken connection apart from a failing disk.
type trackedReader struct {
	r   io.Reader
	err error
}

func (t *trackedReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && err != io.EOF {
		t.err = err
	}
	return n, err
}

// Commit finishes an upload: KeyEnvelope is set for a new node, Revision for an existing one.
type Commit struct {
	RecordsRoot        [sha256.Size]byte
	KeyEnvelope        []byte
	VaultVersion       int64
	Revision           *int64
	MetaEnvelope       []byte
	ContentKeyEnvelope []byte
	ManifestEnvelope   []byte
}

func (s *Service) Commit(ctx context.Context, p identity.Principal, id string, c Commit) (files.Node, error) {
	n, released, err := s.commit(ctx, p, id, c)
	files.Purge(ctx, s.db, s.store, s.log, released)
	return n, err
}

func (s *Service) commit(ctx context.Context, p identity.Principal, id string, c Commit) (node files.Node, released []string, err error) {
	userID := p.UserID
	defer s.store.LockContent(id)()
	u, err := load(ctx, s.db.Read(), userID, id)
	if files.Is(err, files.NotFound) {
		node, err = s.committed(ctx, userID, id, c)
		return node, nil, err
	}
	if err != nil {
		return files.Node{}, nil, err
	}
	if err := s.checkRecords(ctx, u, c.RecordsRoot); err != nil {
		return files.Node{}, nil, err
	}
	var replaced []string
	if c.Revision != nil {
		if n, err := files.Load(ctx, s.db.Read(), userID, u.NodeID); err == nil && n.Content != nil {
			replaced = append(replaced, n.Content.ID)
		}
	}
	times, err := files.ReadObjectTimes(ctx, s.store, replaced)
	if err != nil {
		return files.Node{}, nil, err
	}
	// Moving the content can outlast the client, and stopping between the disk and the database would undo it.
	ctx = context.WithoutCancel(ctx)
	fresh := !s.store.HasObject(id)
	err = s.store.Commit(id, u.RecordSizes())
	if errors.Is(err, storage.ErrIncomplete) || errors.Is(err, storage.ErrNotFound) {
		s.log.Error("stored chunks do not match the database", "content_id", id, "error", err)
		return files.Node{}, nil, files.Errorf(files.Conflict, "stored chunks are incomplete; start a new upload")
	}
	if err != nil {
		return files.Node{}, nil, fmt.Errorf("commit content: %w", err)
	}

	accepted := false
	err = files.Write(ctx, s.db, p, func(tx *sql.Tx) error {
		if _, err := load(ctx, tx, userID, id); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		if _, err := tx.ExecContext(ctx, `INSERT INTO contents (id, user_id, encrypted_size, chunk_size, chunk_count, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`, id, userID, u.EncryptedSize, u.ChunkSize, u.ChunkCount, now); err != nil {
			return err
		}
		if c.Revision == nil {
			err = createNode(ctx, tx, userID, u, c, now)
		} else {
			released, err = replaceContent(ctx, tx, userID, u, c, now, times)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM uploads WHERE content_id = ?`, id); err != nil {
			return err
		}
		node, err = files.Load(ctx, tx, userID, u.NodeID)
		accepted = err == nil
		return err
	})
	if err != nil {
		// Only a refusal is certain to be rolled back, and only a fresh object is certain to be ours.
		if fresh && !accepted {
			if err := s.store.Reopen(id); err != nil {
				s.log.Warn("refused content stays unreferenced", "content_id", id, "error", err)
			}
		}
		return files.Node{}, nil, err
	}
	return node, released, nil
}

func createNode(ctx context.Context, tx *sql.Tx, userID string, u Upload, c Commit, now int64) error {
	_, found, err := files.FindForCreate(ctx, tx, userID, u.NodeID)
	if err != nil {
		return err
	}
	if found {
		return files.Errorf(files.Conflict, "the file already exists")
	}
	if err := files.CheckVaultVersion(ctx, tx, userID, c.VaultVersion); err != nil {
		return err
	}
	if err := files.CheckParent(ctx, tx, userID, u.ParentID, ""); files.Is(err, files.NotFound) {
		// 404 would tell the client that the upload is gone.
		return files.Errorf(files.Conflict, "the parent folder no longer exists")
	} else if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO nodes (id, user_id, parent_id, kind, key_envelope, meta_envelope,
		content_id, content_key_envelope, manifest_envelope, created_at, updated_at)
		VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?, ?)`,
		u.NodeID, userID, u.ParentID, c.KeyEnvelope, c.MetaEnvelope, u.ContentID, c.ContentKeyEnvelope, c.ManifestEnvelope, now, now)
	return err
}

func replaceContent(ctx context.Context, tx *sql.Tx, userID string, u Upload, c Commit, now int64, times files.ObjectTimes) ([]string, error) {
	node, err := files.LoadLive(ctx, tx, userID, u.NodeID)
	if files.Is(err, files.NotFound) {
		return nil, files.Errorf(files.Conflict, "the file no longer exists")
	}
	if err != nil {
		return nil, err
	}
	if node.Kind != files.KindFile {
		return nil, files.Errorf(files.Conflict, "a folder cannot have content")
	}
	if node.Revision != *c.Revision {
		return nil, files.Errorf(files.Conflict, "the file was changed elsewhere")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET meta_envelope = ?, content_id = ?, content_key_envelope = ?,
		manifest_envelope = ?, updated_at = ?, revision = revision + 1 WHERE id = ? AND user_id = ?`,
		c.MetaEnvelope, u.ContentID, c.ContentKeyEnvelope, c.ManifestEnvelope, now, u.NodeID, userID); err != nil {
		return nil, err
	}
	free, err := files.ReleaseContent(ctx, tx, userID, node.Content.ID, times)
	if err != nil || !free {
		return nil, err
	}
	return []string{node.Content.ID}, nil
}

func (s *Service) checkRecords(ctx context.Context, u Upload, want [sha256.Size]byte) error {
	rows, err := s.db.Read().QueryContext(ctx, `SELECT sha256 FROM upload_chunks WHERE content_id = ? ORDER BY idx`, u.ContentID)
	if err != nil {
		return err
	}
	defer rows.Close()
	root := sha256.New()
	var count int64
	for rows.Next() {
		var sum []byte
		if err := rows.Scan(&sum); err != nil {
			return err
		}
		root.Write(sum)
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != u.ChunkCount {
		return files.Errorf(files.Conflict, fmt.Sprintf("%d of %d chunks are missing", u.ChunkCount-count, u.ChunkCount))
	}
	if subtle.ConstantTimeCompare(root.Sum(nil), want[:]) != 1 {
		return files.Errorf(files.Conflict, "records_root does not match the received chunks")
	}
	return nil
}

// committed answers a repeated commit; the content key envelope tells the original node from its copies.
func (s *Service) committed(ctx context.Context, userID, id string, c Commit) (files.Node, error) {
	var nodeID sql.NullString
	err := s.db.Read().QueryRowContext(ctx, `SELECT (SELECT id FROM nodes WHERE content_id = contents.id AND user_id = contents.user_id
		AND content_key_envelope = ? ORDER BY created_at LIMIT 1) FROM contents WHERE id = ? AND user_id = ?`,
		c.ContentKeyEnvelope, id, userID).Scan(&nodeID)
	if errors.Is(err, sql.ErrNoRows) {
		return files.Node{}, errNotFound
	}
	if err != nil {
		return files.Node{}, err
	}
	if !nodeID.Valid {
		return files.Node{}, files.Errorf(files.Conflict, "the content was committed with different fields")
	}
	return files.Load(ctx, s.db.Read(), userID, nodeID.String)
}

// Abort cancels an upload and frees its reservation.
func (s *Service) Abort(ctx context.Context, p identity.Principal, id string) error {
	removed, err := s.discard(ctx, func(tx *sql.Tx) error { return identity.Recheck(ctx, tx, p) }, id, `user_id = ?`, p.UserID)
	if err == nil && !removed {
		return errNotFound
	}
	return err
}

// Expire removes uploads without recent activity; run it periodically.
func (s *Service) Expire(ctx context.Context) error {
	now := time.Now().UnixMilli()
	rows, err := s.db.Read().QueryContext(ctx, `SELECT content_id FROM uploads WHERE expires_at <= ?`, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	removed := 0
	for _, id := range ids {
		ok, err := s.discard(ctx, func(*sql.Tx) error { return nil }, id, `expires_at <= ?`, now)
		if err != nil {
			return err
		}
		if ok {
			removed++
		}
	}
	if removed > 0 {
		s.log.Info("expired uploads removed", "count", removed)
	}
	return nil
}

func (s *Service) discard(ctx context.Context, check func(*sql.Tx) error, id, condition string, arg any) (bool, error) {
	defer s.store.LockContent(id)()
	var n int64
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := check(tx); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM uploads WHERE content_id = ? AND `+condition, id, arg)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	if err != nil || n == 0 {
		return false, err
	}
	if err := s.store.Abort(id); err != nil {
		s.log.Warn("upload could not be removed yet", "content_id", id, "error", err)
	}
	// Another version of the database may list it, so only an administrator can delete it.
	if s.store.HasObject(id) {
		s.log.Warn("a cancelled upload leaves an unreferenced object", "content_id", id)
	}
	return true, nil
}

// Sweep removes leftovers of uploads that the database does not know, but never an object; run it periodically.
func (s *Service) Sweep(ctx context.Context) error {
	res, err := s.store.SweepUploads(ctx, func(ctx context.Context, id string) (bool, error) {
		var used bool
		err := s.db.Read().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM uploads WHERE content_id = ?)`, id).Scan(&used)
		return used, err
	})
	if res != (storage.SweepResult{}) {
		s.log.Info("unfinished uploads without a record removed", "uploads", res.Uploads, "temp_files", res.TempFiles)
	}
	return errors.Join(err, s.store.CleanObjectTemp())
}

// PurgeReleased retries deletions of contents that users deleted.
func (s *Service) PurgeReleased(ctx context.Context) error {
	return files.PurgeReleased(ctx, s.db, s.store, s.log)
}
