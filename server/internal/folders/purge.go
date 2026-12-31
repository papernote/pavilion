package folders

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
)

// Bounds one transaction so large deletions neither block others nor fill temp space.
const purgeItems = 1000

// condition is a SQL predicate over a node or its ancestors, with value bound as ?2.
type target struct {
	userID    string
	condition string
	value     any
}

func (s *Service) Delete(ctx context.Context, actor files.Actor, id string) error {
	// A closed browser must not leave half of the work.
	ctx = context.WithoutCancel(ctx)
	return s.purge(ctx, actor, "node_deleted", "node "+id, target{actor.UserID, `id = ?2`, id}, func(tx *sql.Tx) error {
		if err := identity.Recheck(ctx, tx, actor.Principal); err != nil {
			return err
		}
		n, err := files.Load(ctx, tx, actor.UserID, id)
		if err == nil && n.TrashedAt == nil {
			return files.Errorf(files.Conflict, "only trashed files and folders can be deleted")
		}
		return err
	})
}

// Removes what was trashed at or before the given time.
func (s *Service) EmptyTrash(ctx context.Context, actor files.Actor, before int64) error {
	ctx = context.WithoutCancel(ctx)
	return s.purge(ctx, actor, "trash_emptied", "trash", target{actor.UserID, `trashed_at <= ?2`, before}, func(tx *sql.Tx) error {
		return identity.Recheck(ctx, tx, actor.Principal)
	})
}

// Deletes deepest folders first, so repeating it finishes an interrupted deletion; check runs in every transaction.
func (s *Service) purge(ctx context.Context, actor files.Actor, event, what string, t target, check func(*sql.Tx) error) error {
	total, err := s.purgeAll(ctx, t, check)
	if total == 0 {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	return errors.Join(err, s.db.Write(ctx, func(tx *sql.Tx) error {
		return admin.RecordTx(ctx, tx, admin.Event{UserID: actor.UserID, Type: event, IP: actor.IP, Detail: fmt.Sprintf("%s, %d items", what, total)})
	}))
}

func (s *Service) purgeAll(ctx context.Context, t target, check func(*sql.Tx) error) (total int64, err error) {
	p, err := s.plan(ctx, t)
	if err != nil {
		return 0, err
	}
	for first := true; first || !p.done(); first = false {
		n, err := s.purgeNext(ctx, p, check)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// DeleteAll removes the whole tree of a user who can no longer change it.
func (s *Service) DeleteAll(ctx context.Context, userID string) error {
	_, err := s.purgeAll(ctx, target{userID, `parent_id IS ?2`, nil}, func(*sql.Tx) error { return nil })
	return err
}

type file struct{ id, content string }

// plan is what remains to be deleted: single files, and folders after all folders below them.
type plan struct {
	target
	files   []file
	folders []string
}

func (p *plan) done() bool { return len(p.files) == 0 && len(p.folders) == 0 }

func (s *Service) plan(ctx context.Context, t target) (*plan, error) {
	p := &plan{target: t}
	var err error
	p.files, err = queryFiles(ctx, s.db.Read(), `SELECT id, content_id FROM nodes WHERE user_id = ?1 AND kind = 'file' AND `+t.condition, t.userID, t.value)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Read().QueryContext(ctx, `WITH RECURSIVE doomed(id, parent_id) AS (
		SELECT id, parent_id FROM nodes WHERE user_id = ?1 AND kind = 'folder' AND `+t.condition+`
		UNION
		SELECT n.id, n.parent_id FROM doomed CROSS JOIN nodes n ON n.user_id = ?1 AND n.parent_id = doomed.id AND n.kind = 'folder'
	) SELECT id, coalesce(parent_id, '') FROM doomed`, t.userID, t.value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	parents := map[string]string{}
	for rows.Next() {
		var id, parent string
		if err := rows.Scan(&id, &parent); err != nil {
			return nil, err
		}
		parents[id] = parent
	}
	p.folders = deepestFirst(parents)
	return p, rows.Err()
}

func deepestFirst(parents map[string]string) []string {
	children := map[string][]string{}
	order := make([]string, 0, len(parents))
	for id, parent := range parents {
		if _, ok := parents[parent]; ok {
			children[parent] = append(children[parent], id)
		} else {
			order = append(order, id)
		}
	}
	for i := 0; i < len(order); i++ {
		order = append(order, children[order[i]]...)
	}
	slices.Reverse(order)
	return order
}

func queryFiles(ctx context.Context, q files.Querier, query string, args ...any) ([]file, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []file
	for rows.Next() {
		var f file
		if err := rows.Scan(&f.id, &f.content); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// group is a part of a batch: files of one folder, or single files when folder is empty.
type group struct {
	folder string
	files  []file
	// last means that no files remain, so the folder goes too.
	last bool
}

// next takes the next batch from the plan; a folder with more files than fit stays in it.
func (p *plan) next(ctx context.Context, q files.Querier) ([]group, error) {
	if n := min(len(p.files), purgeItems); n > 0 {
		g := group{files: p.files[:n]}
		p.files = p.files[n:]
		return []group{g}, nil
	}
	var out []group
	for room := purgeItems; room > 0 && len(p.folders) > 0; {
		found, err := queryFiles(ctx, q, `SELECT id, content_id FROM nodes WHERE user_id = ? AND parent_id = ? AND kind = 'file' LIMIT ?`,
			p.userID, p.folders[0], room)
		if err != nil {
			return nil, err
		}
		g := group{p.folders[0], found, len(found) < room}
		out = append(out, g)
		if !g.last {
			break
		}
		p.folders = p.folders[1:]
		room -= len(found) + 1
	}
	return out, nil
}

func (s *Service) purgeNext(ctx context.Context, p *plan, check func(*sql.Tx) error) (count int64, err error) {
	groups, err := p.next(ctx, s.db.Read())
	if err != nil {
		return 0, err
	}
	var contents []string
	for _, g := range groups {
		for _, f := range g.files {
			contents = append(contents, f.content)
		}
	}
	times, err := files.ReadObjectTimes(ctx, s.store, contents)
	if err != nil {
		return 0, err
	}
	var released []string
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := check(tx); err != nil {
			return err
		}
		for _, g := range groups {
			if doomed, err := p.isDoomed(ctx, tx, g.folder); err != nil {
				return err
			} else if !doomed {
				// A folder that was restored meanwhile keeps the rest of its files.
				if !g.last {
					p.folders = p.folders[1:]
				}
				continue
			}
			n, free, err := p.remove(ctx, tx, g, times)
			if err != nil {
				return err
			}
			count += n
			released = append(released, free...)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	files.Purge(ctx, s.db, s.store, s.log, released)
	return count, nil
}

// isDoomed looks again at the folders above, because they can change between two transactions.
func (p *plan) isDoomed(ctx context.Context, tx *sql.Tx, folder string) (doomed bool, err error) {
	if folder == "" {
		return true, nil
	}
	err = tx.QueryRowContext(ctx, `WITH RECURSIVE path(id, parent_id, trashed_at) AS (
		SELECT id, parent_id, trashed_at FROM nodes WHERE id = ?3 AND user_id = ?1
		UNION
		SELECT n.id, n.parent_id, n.trashed_at FROM path CROSS JOIN nodes n ON n.id = path.parent_id AND n.user_id = ?1
	) SELECT EXISTS (SELECT 1 FROM path WHERE `+p.condition+`)`, p.userID, p.value, folder).Scan(&doomed)
	return doomed, err
}

func (p *plan) remove(ctx context.Context, tx *sql.Tx, g group, times files.ObjectTimes) (count int64, released []string, err error) {
	condition, value := p.condition, p.value
	if g.folder != "" {
		// The plus keeps SQLite from reading the whole folder for every batch.
		condition, value = `+parent_id = ?2`, g.folder
	}
	if len(g.files) > 0 {
		ids := make([]string, len(g.files))
		for i, f := range g.files {
			ids[i] = f.id
		}
		list, _ := json.Marshal(ids)
		gone, err := queryFiles(ctx, tx, `DELETE FROM nodes WHERE id IN (SELECT value FROM json_each(?3)) AND +user_id = ?1 AND kind = 'file' AND `+
			condition+` RETURNING id, content_id`, p.userID, value, string(list))
		if err != nil {
			return 0, nil, err
		}
		contents := make([]string, len(gone))
		for i, f := range gone {
			contents[i] = f.content
		}
		if released, err = files.ReleaseContents(ctx, tx, p.userID, contents, times); err != nil {
			return 0, nil, err
		}
		count = int64(len(gone))
	}
	if g.folder == "" || !g.last {
		return count, released, nil
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?1 AND user_id = ?2 AND NOT EXISTS (SELECT 1 FROM nodes WHERE parent_id = ?1)`, g.folder, p.userID)
	if err != nil {
		return 0, nil, err
	}
	n, err := res.RowsAffected()
	return count + n, released, err
}
