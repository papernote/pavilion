// Package files holds nodes, their contents and the rules shared by every change to the tree.
package files

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pavilion/server/internal/identity"
)

const (
	KindFile   = "file"
	KindFolder = "folder"

	recentLimit = 100

	// MaxDepth limits how deep folders can be nested, because every access walks up to the root.
	MaxDepth = 100
)

// Actor is who performs a change and from where, for security events.
type Actor struct {
	identity.Principal
	IP string
}

type Node struct {
	ID           string
	ParentID     *string
	Kind         string
	KeyEnvelope  []byte
	MetaEnvelope []byte
	Content      *Content
	Starred      bool
	Revision     int64
	CreatedAt    int64
	UpdatedAt    int64
	TrashedAt    *int64
}

// Querier is implemented by *sql.DB and *sql.Tx.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const selectNode = `SELECT n.id, n.parent_id, n.kind, n.key_envelope, n.meta_envelope,
	n.content_id, c.encrypted_size, c.chunk_size, c.chunk_count, n.content_key_envelope, n.manifest_envelope,
	n.starred, n.revision, n.created_at, n.updated_at, n.trashed_at
	FROM nodes n LEFT JOIN contents c ON c.id = n.content_id `

// withLive selects only folders outside the trash, because a list of all files would fill the space for temporary files.
// The CROSS JOINs keep SQLite from scanning all nodes for every step.
const withLive = `WITH RECURSIVE live(id) AS (
	SELECT id FROM nodes WHERE user_id = ?1 AND parent_id IS NULL AND kind = 'folder' AND trashed_at IS NULL
	UNION
	SELECT n.id FROM live CROSS JOIN nodes n ON n.user_id = ?1 AND n.parent_id = live.id AND n.kind = 'folder' AND n.trashed_at IS NULL
) `

// These conditions need withLive; a trashed node below another trashed folder comes and goes with that folder.
const (
	inLive     = `(n.parent_id IS NULL OR n.parent_id IN (SELECT id FROM live))`
	isLive     = `n.trashed_at IS NULL AND ` + inLive
	trashRoots = `n.trashed_at IS NOT NULL AND ` + inLive
)

// withPath walks from a node of the user up to the root.
const withPath = `WITH RECURSIVE path(id, parent_id, kind, trashed_at, depth) AS (
	SELECT id, parent_id, kind, trashed_at, 0 FROM nodes WHERE id = ?1 AND user_id = ?2
	UNION
	SELECT n.id, n.parent_id, n.kind, n.trashed_at, path.depth + 1 FROM path CROSS JOIN nodes n ON n.id = path.parent_id AND n.user_id = ?2
) `

func scanNode(row interface{ Scan(...any) error }) (Node, error) {
	var (
		n                  Node
		contentID          sql.NullString
		size, chunk, count sql.NullInt64
		key, manifest      []byte
	)
	err := row.Scan(&n.ID, &n.ParentID, &n.Kind, &n.KeyEnvelope, &n.MetaEnvelope,
		&contentID, &size, &chunk, &count, &key, &manifest,
		&n.Starred, &n.Revision, &n.CreatedAt, &n.UpdatedAt, &n.TrashedAt)
	if err != nil {
		return Node{}, err
	}
	if contentID.Valid {
		n.Content = &Content{
			ID:               contentID.String,
			Layout:           Layout{EncryptedSize: size.Int64, ChunkSize: chunk.Int64, ChunkCount: count.Int64},
			KeyEnvelope:      key,
			ManifestEnvelope: manifest,
		}
	}
	return n, nil
}

// Load returns a node of the user; inside a trashed folder it reports the folder's trash time.
func Load(ctx context.Context, q Querier, userID, id string) (Node, error) {
	n, err := scanNode(q.QueryRowContext(ctx, selectNode+`WHERE n.id = ? AND n.user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, errNodeNotFound
	}
	if err != nil {
		return Node{}, err
	}
	if n.TrashedAt == nil && n.ParentID != nil {
		err := q.QueryRowContext(ctx, withPath+`SELECT trashed_at FROM path WHERE trashed_at IS NOT NULL
			ORDER BY depth LIMIT 1`, id, userID).Scan(&n.TrashedAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Node{}, err
		}
	}
	return n, nil
}

// LoadLive is Load for changes that trashed nodes do not allow.
func LoadLive(ctx context.Context, q Querier, userID, id string) (Node, error) {
	n, err := Load(ctx, q, userID, id)
	if err == nil && n.TrashedAt != nil {
		return Node{}, Errorf(Conflict, "the file or folder is in the trash")
	}
	return n, err
}

// CheckParent verifies that parent can hold a node; moving is the node being moved, or "" for a new one.
func CheckParent(ctx context.Context, q Querier, userID string, parent *string, moving string) error {
	if parent == nil {
		return nil
	}
	rows, err := q.QueryContext(ctx, withPath+`SELECT id, kind, trashed_at IS NOT NULL FROM path ORDER BY depth`, *parent, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	depth := 0
	for rows.Next() {
		var id, kind string
		var trashed bool
		if err := rows.Scan(&id, &kind, &trashed); err != nil {
			return err
		}
		depth++
		switch {
		case kind != KindFolder:
			return Errorf(Conflict, "the parent is not a folder")
		case id == moving:
			return Errorf(Conflict, "a folder cannot be moved into itself")
		case trashed:
			return Errorf(Conflict, "the parent folder is in the trash")
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if depth == 0 {
		return Errorf(NotFound, "parent folder not found")
	}
	return checkDepth(ctx, q, userID, depth, moving)
}

// checkDepth verifies that a node, with everything below it when it moves, fits below depth folders.
func checkDepth(ctx context.Context, q Querier, userID string, depth int, moving string) error {
	if moving != "" {
		var current int
		if err := q.QueryRowContext(ctx, withPath+`SELECT count(*) - 1 FROM path`, moving, userID).Scan(&current); err != nil {
			return err
		}
		if depth <= current {
			return nil
		}
	}
	tooDeep := depth >= MaxDepth
	if !tooDeep && moving != "" {
		err := q.QueryRowContext(ctx, `WITH RECURSIVE below(id, depth) AS (
			SELECT ?1, ?3 + 1
			UNION
			SELECT n.id, below.depth + 1 FROM below CROSS JOIN nodes n ON n.user_id = ?2 AND n.parent_id = below.id
		) SELECT EXISTS (SELECT 1 FROM below WHERE depth > ?4)`, moving, userID, depth, MaxDepth).Scan(&tooDeep)
		if err != nil {
			return err
		}
	}
	if tooDeep {
		return Errorf(Invalid, fmt.Sprintf("files and folders can be nested at most %d levels deep", MaxDepth))
	}
	return nil
}

// CheckVaultVersion rejects data sealed under a vault key that has since been rotated.
func CheckVaultVersion(ctx context.Context, q Querier, userID string, version int64) error {
	var current int64
	if err := q.QueryRowContext(ctx, `SELECT vault_version FROM users WHERE id = ?`, userID).Scan(&current); err != nil {
		return err
	}
	if current != version {
		return Errorf(Conflict, "the vault key has changed")
	}
	return nil
}

func SameParent(a, b *string) bool {
	return a == b || a != nil && b != nil && *a == *b
}
