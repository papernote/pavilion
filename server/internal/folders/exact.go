package folders

import (
	"context"
	"database/sql"
	"fmt"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/files"
)

// Version names a node together with the revision that the caller has seen.
type Version struct {
	ID       string
	Revision int64
}

// DeleteExact permanently removes unchanged nodes outside of the trash, and returns the IDs that no longer exist, so it can be repeated.
// A folder only goes when nothing is left in it, so list what is below it first.
func (s *Service) DeleteExact(ctx context.Context, actor files.Actor, nodes []Version) (gone []string, err error) {
	ctx = context.WithoutCancel(ctx)
	var contents []string
	for _, v := range nodes {
		n, err := files.Load(ctx, s.db.Read(), actor.UserID, v.ID)
		if files.Is(err, files.NotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if n.Content != nil {
			contents = append(contents, n.Content.ID)
		}
	}
	times, err := files.ReadObjectTimes(ctx, s.store, contents)
	if err != nil {
		return nil, err
	}
	var released []string
	err = files.Write(ctx, s.db, actor.Principal, func(tx *sql.Tx) error {
		var freed []string
		deleted := 0
		for _, v := range nodes {
			n, err := files.LoadLive(ctx, tx, actor.UserID, v.ID)
			if files.Is(err, files.NotFound) {
				gone = append(gone, v.ID)
				continue
			}
			if files.Is(err, files.Conflict) || err == nil && n.Revision != v.Revision {
				continue
			}
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?1 AND NOT EXISTS (SELECT 1 FROM nodes WHERE parent_id = ?1)`, v.ID)
			if err != nil {
				return err
			}
			if count, err := res.RowsAffected(); err != nil {
				return err
			} else if count == 0 {
				continue
			}
			deleted++
			gone = append(gone, v.ID)
			if n.Content != nil {
				freed = append(freed, n.Content.ID)
			}
		}
		if deleted == 0 {
			return nil
		}
		if released, err = files.ReleaseContents(ctx, tx, actor.UserID, freed, times); err != nil {
			return err
		}
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: "node_deleted", IP: actor.IP, Detail: fmt.Sprintf("%d items", deleted)})
	})
	if err != nil {
		return nil, err
	}
	files.Purge(ctx, s.db, s.store, s.log, released)
	return gone, nil
}
