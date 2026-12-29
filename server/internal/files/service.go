package files

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"os"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

type Service struct {
	db    *database.DB
	store *storage.Store
	log   *slog.Logger
}

func NewService(db *database.DB, store *storage.Store, log *slog.Logger) *Service {
	return &Service{db: db, store: store, log: log}
}

func (s *Service) Get(ctx context.Context, userID, id string) (Node, error) {
	return Load(ctx, s.db.Read(), userID, id)
}

// Children calls fn for each node in a folder that is not trashed; a nil parent is the root.
func (s *Service) Children(ctx context.Context, userID string, parent *string, fn func(Node) error) error {
	if parent == nil {
		return s.list(ctx, fn, selectNode+`WHERE n.user_id = ?1 AND n.parent_id IS NULL AND n.trashed_at IS NULL`, userID)
	}
	if err := s.checkFolder(ctx, userID, *parent); err != nil {
		return err
	}
	return s.list(ctx, fn, selectNode+`WHERE n.user_id = ?1 AND n.parent_id = ?2 AND n.trashed_at IS NULL`, userID, *parent)
}

// checkFolder verifies that a folder can be listed.
func (s *Service) checkFolder(ctx context.Context, userID, id string) error {
	folder, err := Load(ctx, s.db.Read(), userID, id)
	if err != nil {
		return err
	}
	if folder.Kind != KindFolder || folder.TrashedAt != nil {
		return Errorf(NotFound, "folder not found")
	}
	return nil
}

// FolderSize is the plaintext size of all files below a folder; copies count separately although they share content.
type FolderSize struct {
	ID   string
	Size int64
}

// ChildSizes calls fn for each folder that Children lists.
func (s *Service) ChildSizes(ctx context.Context, userID string, parent *string, fn func(FolderSize) error) error {
	if parent != nil {
		if err := s.checkFolder(ctx, userID, *parent); err != nil {
			return err
		}
	}
	return s.sizes(ctx, userID, parent, false, `n.parent_id IS ?2 AND n.trashed_at IS NULL`, fn)
}

// ViewSizes calls fn for each folder in starred or trash.
func (s *Service) ViewSizes(ctx context.Context, userID, view string, fn func(FolderSize) error) error {
	switch view {
	case "starred":
		return s.sizes(ctx, userID, nil, false, `n.starred = 1 AND `+isLive, fn)
	case "trash":
		return s.sizes(ctx, userID, nil, true, trashRoots, fn)
	}
	return Errorf(Invalid, "view must be starred or trash")
}

// sizes includes items that were trashed earlier only for folders in the trash, which take them along when deleted.
func (s *Service) sizes(ctx context.Context, userID string, parent *string, trashed bool, roots string, fn func(FolderSize) error) error {
	// Files are added up inside each folder, so that temporary space depends only on the number of folders.
	rows, err := s.db.Bulk().QueryContext(ctx, withLive+`, below(root, id) AS (
		SELECT n.id, n.id FROM nodes n WHERE n.user_id = ?1 AND n.kind = 'folder' AND `+roots+`
		UNION
		SELECT below.root, n.id FROM below CROSS JOIN nodes n
			ON n.user_id = ?1 AND n.parent_id = below.id AND n.kind = 'folder' AND (?3 OR n.trashed_at IS NULL)
	) SELECT below.root, sum((
			SELECT coalesce(sum(c.encrypted_size - c.chunk_count * ?4), 0) FROM nodes n CROSS JOIN contents c ON c.id = n.content_id
			WHERE n.user_id = ?1 AND n.parent_id = below.id AND (?3 OR n.trashed_at IS NULL)
		)) FROM below GROUP BY below.root`,
		userID, parent, trashed, recordOverhead)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var f FolderSize
		if err := rows.Scan(&f.ID, &f.Size); err != nil {
			return err
		}
		if err := fn(f); err != nil {
			return err
		}
	}
	return rows.Err()
}

// View calls fn for each node of recent, starred, trash, shared or all.
func (s *Service) View(ctx context.Context, userID, view string, fn func(Node) error) error {
	const live = withLive + selectNode + `WHERE n.user_id = ?1 AND ` + isLive + ` `
	switch view {
	case "all":
		return s.list(ctx, fn, live, userID)
	case "starred":
		return s.list(ctx, fn, live+`AND n.starred = 1`, userID)
	case "shared":
		return s.list(ctx, fn, live+`AND EXISTS (SELECT 1 FROM share_items i WHERE i.node_id = n.id AND i.owner_id = ?1
			AND NOT EXISTS (SELECT 1 FROM share_items p WHERE p.share_id = i.share_id AND p.node_id = n.parent_id))`, userID)
	case "recent":
		return s.list(ctx, fn, live+`AND n.kind = 'file' ORDER BY n.updated_at DESC, n.id LIMIT ?2`, userID, recentLimit)
	case "trash":
		// Unordered, because sorting every envelope would fill the space for temporary files.
		return s.list(ctx, fn, withLive+selectNode+`WHERE n.user_id = ?1 AND `+trashRoots, userID)
	}
	return Errorf(Invalid, "view must be recent, starred, trash, shared or all")
}

// list reads one snapshot, because clients take a node without its parent for a deletion.
func (s *Service) list(ctx context.Context, fn func(Node) error, query string, args ...any) error {
	rows, err := s.db.Bulk().QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return err
		}
		if err := fn(n); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Copy describes a new file that refers to the current content of an existing one.
type Copy struct {
	ID                 string
	ParentID           *string
	ContentID          string
	VaultVersion       int64
	KeyEnvelope        []byte
	MetaEnvelope       []byte
	ContentKeyEnvelope []byte
}

// Copy shares the stored content, so only its envelopes count towards the quota.
func (s *Service) Copy(ctx context.Context, p identity.Principal, sourceID string, c Copy) (Node, error) {
	var out Node
	userID := p.UserID
	err := Write(ctx, s.db, p, func(tx *sql.Tx) error {
		existing, found, err := FindForCreate(ctx, tx, userID, c.ID)
		if err != nil {
			return err
		}
		if found {
			if existing.Kind != KindFile || existing.Content.ID != c.ContentID || !SameParent(existing.ParentID, c.ParentID) ||
				!bytes.Equal(existing.KeyEnvelope, c.KeyEnvelope) || !bytes.Equal(existing.MetaEnvelope, c.MetaEnvelope) ||
				!bytes.Equal(existing.Content.KeyEnvelope, c.ContentKeyEnvelope) {
				return ErrIDInUse
			}
			out = existing
			return nil
		}
		source, err := LoadLive(ctx, tx, userID, sourceID)
		if err != nil {
			return err
		}
		if source.Kind != KindFile {
			return Errorf(Invalid, "only files can be copied")
		}
		if source.Content.ID != c.ContentID {
			return Errorf(Conflict, "the file has newer content")
		}
		if err := CheckVaultVersion(ctx, tx, userID, c.VaultVersion); err != nil {
			return err
		}
		if err := CheckParent(ctx, tx, userID, c.ParentID, ""); err != nil {
			return err
		}
		size := NodeSize(c.KeyEnvelope, c.MetaEnvelope, c.ContentKeyEnvelope, source.Content.ManifestEnvelope)
		if err := CheckQuota(ctx, tx, userID, size, 1); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		_, err = tx.ExecContext(ctx, `INSERT INTO nodes (id, user_id, parent_id, kind, key_envelope, meta_envelope,
			content_id, content_key_envelope, manifest_envelope, created_at, updated_at)
			VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?, ?)`,
			c.ID, userID, c.ParentID, c.KeyEnvelope, c.MetaEnvelope,
			c.ContentID, c.ContentKeyEnvelope, source.Content.ManifestEnvelope, now, now)
		if err != nil {
			return err
		}
		out, err = Load(ctx, tx, userID, c.ID)
		return err
	})
	return out, err
}

// ErrIDInUse means the ID belongs to something that differs from the request.
var ErrIDInUse = Errorf(Conflict, "the ID is already in use")

// FindForCreate looks up an ID before it is created; an ID of another user is a conflict.
func FindForCreate(ctx context.Context, tx *sql.Tx, userID, id string) (Node, bool, error) {
	n, err := Load(ctx, tx, userID, id)
	if err == nil {
		return n, true, nil
	}
	if !Is(err, NotFound) {
		return Node{}, false, err
	}
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE id = ?)`, id).Scan(&taken); err != nil {
		return Node{}, false, err
	}
	if taken {
		return Node{}, false, ErrIDInUse
	}
	return Node{}, false, nil
}

// OpenChunk opens a record of the node's current content.
func (s *Service) OpenChunk(ctx context.Context, userID, nodeID, contentID string, index int64) (*os.File, int64, error) {
	return OpenChunk(ctx, s.store, s.log, index, func(ctx context.Context) (Content, error) {
		n, err := s.Get(ctx, userID, nodeID)
		if err != nil {
			return Content{}, err
		}
		if n.Content == nil || n.Content.ID != contentID {
			return Content{}, Errorf(NotFound, "content not found or replaced")
		}
		return *n.Content, nil
	})
}
