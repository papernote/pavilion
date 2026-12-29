package syncer

import (
	"context"
	"errors"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/remote"
)

// replacedCopy keeps a remote version that new content replaces; it moves to the trash after the commit.
type replacedCopy struct {
	ID        crypto.ID  `json:"id"`
	ParentID  *crypto.ID `json:"parent_id"`
	ContentID crypto.ID  `json:"content_id"`
}

// untouched is false once somebody renamed, moved, edited or restored the copy, because each raises its revision.
func (c replacedCopy) untouched(n *api.Node) bool {
	sameParent := (n.ParentID == nil) == (c.ParentID == nil) && (n.ParentID == nil || *n.ParentID == *c.ParentID)
	return n.TrashedAt == nil && n.Revision == 1 && sameParent && n.Content != nil && n.Content.ID == c.ContentID
}

func isGone(err error) bool { return api.IsCode(err, "not_found") || api.IsCode(err, "gone") }

// finishCopies trashes copies that an interrupted run left behind and returns their IDs, which the plan must ignore.
func (r *runner) finishCopies(ctx context.Context, tree *remote.Tree) (map[crypto.ID]bool, error) {
	skip := map[crypto.ID]bool{}
	for original, c := range r.state.Replaced {
		n := tree.Get(c.ID)
		ours := n != nil && c.untouched(&n.Node) && tree.IsLive(original)
		if !r.opts.DryRun {
			live, err := r.s.IsLive(ctx, original)
			if err == nil {
				err = r.trashOrKeep(ctx, original, live)
			}
			if err != nil {
				return nil, err
			}
			ours = ours && live
		}
		if ours {
			skip[c.ID] = true
		}
	}
	return skip, nil
}

// trashCopy keeps the copy as an ordinary file if the original was deleted, because it may be the only version left.
func (r *runner) trashCopy(ctx context.Context, original crypto.ID) error {
	if _, ok := r.state.Replaced[original]; !ok {
		return nil
	}
	live, err := r.s.IsLive(ctx, original)
	if err != nil {
		return err
	}
	return r.trashOrKeep(ctx, original, live)
}

// trashOrKeep forgets the copy in any case, so that a kept or restored one belongs to the user.
func (r *runner) trashOrKeep(ctx context.Context, original crypto.ID, trash bool) error {
	c := r.state.Replaced[original]
	if !trash {
		delete(r.state.Replaced, original)
		return r.save()
	}
	n, err := r.s.Client.Node(ctx, c.ID)
	if err == nil && c.untouched(n) {
		err = r.s.Client.Trash(ctx, c.ID)
	}
	if err != nil && !isGone(err) {
		return err
	}
	delete(r.state.Replaced, original)
	return r.save()
}

// preserve copies the current remote version; a restarted upload uses the copy that it already made.
func (r *runner) preserve(ctx context.Context, n *remote.Node) error {
	if c, ok := r.state.Replaced[n.ID]; ok {
		found, err := r.s.Client.Node(ctx, c.ID)
		if err == nil && c.ContentID == n.Content.ID && c.untouched(found) {
			return nil
		}
		if err != nil && !isGone(err) {
			return err
		}
		if err := r.trashCopy(ctx, n.ID); err != nil {
			return err
		}
	}
	// Without this record an interruption would leave a copy that looks like a new file.
	c := replacedCopy{ID: crypto.NewID(), ParentID: n.ParentID, ContentID: n.Content.ID}
	r.state.Replaced[n.ID] = c
	if err := r.save(); err != nil {
		return err
	}
	return r.s.CopyFile(ctx, n, c.ID, labelledName(n.Meta.Name, "replaced "+r.opts.Now().Format("2006-01-02 15.04.05")))
}

// uploadFailed trashes the copy unless the run stops anyway; then the next run does it.
func (r *runner) uploadFailed(ctx context.Context, original crypto.ID, err error) error {
	if ctx.Err() != nil || isFatal(err) {
		return err
	}
	if cleanup := r.trashCopy(ctx, original); cleanup != nil && isFatal(cleanup) {
		return errors.Join(cleanup, err)
	}
	return err
}
