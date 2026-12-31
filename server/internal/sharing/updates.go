package sharing

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/files"
)

// Updating is a share that takes new items, with what is inside its folders but not shared yet.
type Updating struct {
	Share
	OwnerEnvelope []byte
	// Missing counts all such items; Items holds those that still fit, folders before their contents.
	Missing int64
	Items   []Item
}

// markPicked marks the top level of a new share, which has to hold a folder.
func markPicked(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE share_items AS i SET picked = 1 WHERE i.share_id = ? AND NOT EXISTS (
		SELECT 1 FROM nodes n CROSS JOIN share_items p ON p.share_id = i.share_id AND p.node_id = n.parent_id WHERE n.id = i.node_id)`, id); err != nil {
		return err
	}
	var hasFolder bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM share_items i CROSS JOIN nodes n ON n.id = i.node_id
		WHERE i.share_id = ? AND i.picked = 1 AND n.kind = 'folder')`, id).Scan(&hasFolder)
	if err == nil && !hasFolder {
		return files.Errorf(files.Invalid, "only a share of a folder can take new files")
	}
	return err
}

// Follow notes which updating shares hold a node through a folder above it; leave then ends those that it left.
func Follow(ctx context.Context, tx *sql.Tx, userID, nodeID string) (leave func(trashed bool) error, err error) {
	before, err := holding(ctx, tx, userID, nodeID)
	if err != nil {
		return nil, err
	}
	return func(trashed bool) error {
		if len(before) == 0 {
			return nil
		}
		after, err := holding(ctx, tx, userID, nodeID)
		if err != nil {
			return err
		}
		for share := range before {
			if after[share] && !trashed {
				continue
			}
			// Picked items stay shared wherever they are, together with what is below them.
			if _, err := tx.ExecContext(ctx, `WITH RECURSIVE gone(id) AS (
				SELECT n.id FROM nodes n WHERE n.id = ?2 AND n.user_id = ?3 AND NOT `+picked+`
				UNION
				SELECT n.id FROM gone CROSS JOIN nodes n ON n.user_id = ?3 AND n.parent_id = gone.id WHERE NOT `+picked+`
			) DELETE FROM share_items WHERE share_id = ?1 AND node_id IN (SELECT id FROM gone)`, share, nodeID, userID); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

const picked = `EXISTS (SELECT 1 FROM share_items p WHERE p.share_id = ?1 AND p.node_id = n.id AND p.picked = 1)`

func holding(ctx context.Context, tx *sql.Tx, userID, nodeID string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE above(id) AS (
			SELECT parent_id FROM nodes WHERE id = ?1 AND user_id = ?2
			UNION
			SELECT n.parent_id FROM above CROSS JOIN nodes n ON n.id = above.id
		) SELECT DISTINCT i.share_id FROM above CROSS JOIN share_items i ON i.node_id = above.id AND i.picked = 1
		CROSS JOIN shares s ON s.id = i.share_id AND s.owner_envelope IS NOT NULL`, nodeID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Incomplete passes on every updating share of the user with what its owner still has to add.
func (s *Service) Incomplete(ctx context.Context, userID string, fn func(Updating) error) error {
	tx, err := s.db.Bulk().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT s.id, s.type, s.recipient_id, u.username, s.owner_envelope,
		(SELECT count(*) FROM share_items WHERE share_id = s.id) FROM shares s LEFT JOIN users u ON u.id = s.recipient_id
		WHERE s.owner_id = ?1 AND s.owner_envelope IS NOT NULL AND (s.expires_at IS NULL OR s.expires_at > ?2)
		ORDER BY s.created_at DESC, s.id`, userID, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var u Updating
		if err := rows.Scan(&u.ID, &u.Type, &u.RecipientID, &u.RecipientName, &u.OwnerEnvelope, &u.ItemCount); err != nil {
			return err
		}
		if err := findMissing(ctx, tx, userID, &u); err != nil {
			return err
		}
		if err := fn(u); err != nil {
			return err
		}
	}
	return rows.Err()
}

func findMissing(ctx context.Context, tx *sql.Tx, userID string, u *Updating) error {
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE inside(id, depth) AS (
			SELECT n.id, 0 FROM share_items i CROSS JOIN nodes n ON n.id = i.node_id AND n.user_id = ?2 AND n.kind = 'folder'
			WHERE i.share_id = ?1 AND i.picked = 1 AND `+notTrashed+`
			UNION
			SELECT n.id, inside.depth + 1 FROM inside CROSS JOIN nodes n ON n.user_id = ?2 AND n.parent_id = inside.id AND n.trashed_at IS NULL
		) SELECT n.id, n.key_envelope FROM inside CROSS JOIN nodes n ON n.id = inside.id
		WHERE NOT EXISTS (SELECT 1 FROM share_items i WHERE i.share_id = ?1 AND i.node_id = n.id)
		GROUP BY n.id ORDER BY min(inside.depth), n.id`, u.ID, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item Item
		if err := rows.Scan(&item.NodeID, &item.KeyEnvelope); err != nil {
			return err
		}
		if u.Missing++; u.Missing+u.ItemCount <= MaxItems {
			u.Items = append(u.Items, item)
		}
	}
	return rows.Err()
}

// Add shares more items in the given order and leaves out those that do not belong into the share or no longer fit.
func (s *Service) Add(ctx context.Context, actor files.Actor, id string, items []Item) (added int, err error) {
	err = files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		added = 0
		var count int
		err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM share_items WHERE share_id = s.id) FROM shares s
			WHERE s.id = ? AND s.owner_id = ? AND s.owner_envelope IS NOT NULL AND (s.expires_at IS NULL OR s.expires_at > ?)`,
			id, actor.UserID, time.Now().UnixMilli()).Scan(&count)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		for _, item := range items {
			if count+added == MaxItems {
				break
			}
			// Everything in the share is below a picked folder, so it is enough to look at the parent.
			var fits bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes n
				CROSS JOIN share_items p ON p.share_id = ?1 AND p.node_id = n.parent_id
				WHERE n.id = ?2 AND n.user_id = ?3 AND `+notTrashed+`
				AND NOT EXISTS (SELECT 1 FROM share_items i WHERE i.share_id = ?1 AND i.node_id = n.id))`,
				id, item.NodeID, actor.UserID).Scan(&fits); err != nil {
				return err
			}
			if !fits {
				continue
			}
			err := files.CheckQuota(ctx, tx, actor.UserID, files.ShareItemOverhead+int64(len(item.KeyEnvelope)), 0)
			if added > 0 && files.Is(err, files.QuotaExceeded) {
				break
			}
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO share_items (share_id, node_id, owner_id, key_envelope) VALUES (?, ?, ?, ?)`,
				id, item.NodeID, actor.UserID, item.KeyEnvelope); err != nil {
				return err
			}
			added++
		}
		return nil
	})
	return added, err
}

// StopUpdates forgets the owner's copy of the key, so nothing can be added any more; shared items stay shared.
func (s *Service) StopUpdates(ctx context.Context, actor files.Actor, id string) error {
	return files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE shares SET owner_envelope = NULL WHERE id = ? AND owner_id = ? AND owner_envelope IS NOT NULL`, id, actor.UserID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, errNotFound)
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "share_updates_stopped", IP: actor.IP, Detail: "share " + id})
	})
}
