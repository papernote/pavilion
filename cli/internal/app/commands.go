package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/localfs"
	"pavilion/cli/internal/remote"
	"pavilion/cli/internal/syncer"
	"pavilion/cli/internal/term"
)

// errExists reports a remote name that is already taken.
var errExists = errors.New("already exists")

type statusOutput struct {
	Server         string   `json:"server"`
	Username       string   `json:"username"`
	UserID         string   `json:"user_id"`
	DeviceID       string   `json:"device_id"`
	DeviceName     string   `json:"device_name"`
	State          string   `json:"state"`
	Scopes         []string `json:"scopes"`
	UsedBytes      int64    `json:"used_bytes"`
	QuotaBytes     int64    `json:"quota_bytes"`
	PendingUploads int      `json:"pending_uploads"`
}

func (a *App) status(ctx context.Context, args []string) error {
	fs := newFlags("status")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := a.parse(fs, "", 0, 0, args); err != nil {
		return err
	}
	dir, err := a.openStore()
	if err != nil {
		return err
	}
	c, err := dir.LoadCredentials()
	if err != nil {
		return err
	}
	client, err := a.client(c)
	if err != nil {
		return err
	}
	me, err := client.Me(ctx)
	if err != nil {
		return err
	}
	if err := remote.CheckIdentity(c, me); err != nil {
		return err
	}
	out := statusOutput{
		Server: c.Server, Username: me.User.Username, UserID: c.UserID.String(),
		DeviceID: c.DeviceID.String(), DeviceName: c.DeviceName, State: "ready", Scopes: append([]string{}, me.Scopes...),
		UsedBytes: me.User.UsedBytes, QuotaBytes: me.User.QuotaBytes, PendingUploads: remote.PendingUploads(dir),
	}
	var notReady error
	if _, err := remote.Unlock(client, dir, c, me); errors.Is(err, remote.ErrUnfinished) {
		out.State, notReady = "login unfinished", err
	} else if err != nil {
		return err
	}
	if *asJSON {
		return errors.Join(a.writeJSON(out), notReady)
	}
	quota := "unlimited"
	if out.QuotaBytes > 0 {
		quota = formatSize(out.QuotaBytes)
	}
	a.printf("Server:   %s", out.Server)
	a.printf("User:     %s", term.Clean(out.Username))
	a.printf("Device:   %s (%s)", term.Clean(out.DeviceName), out.DeviceID)
	a.printf("State:    %s", out.State)
	a.printf("Scopes:   %s", term.Clean(strings.Join(out.Scopes, " ")))
	a.printf("Storage:  %s used, quota %s", formatSize(out.UsedBytes), quota)
	if out.PendingUploads > 0 {
		a.printf("Uploads:  %d unfinished; repeat the upload command to resume", out.PendingUploads)
	}
	return notReady
}

type listItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Size     *int64 `json:"size,omitempty"`
	Modified *int64 `json:"modified,omitempty"`
	Error    string `json:"error,omitempty"`
}

func newListItem(n *remote.Node) listItem {
	item := listItem{ID: n.ID.String(), Kind: n.Kind}
	if n.Err != nil {
		item.Error = n.Err.Error()
		return item
	}
	item.Name, item.Modified = n.Meta.Name, n.Meta.Modified
	if !n.IsDir() {
		size, err := n.PlaintextSize()
		if err != nil {
			item.Error = err.Error()
		} else {
			item.Size = &size
		}
	}
	return item
}

func (a *App) ls(ctx context.Context, args []string) error {
	fs := newFlags("ls")
	asJSON := fs.Bool("json", false, "print JSON")
	long := fs.Bool("l", false, "show ID, size and modification time")
	args, err := a.parse(fs, "[remote path]", 0, 1, args)
	if err != nil {
		return err
	}
	path := "/"
	if len(args) == 1 {
		path = args[0]
	}
	s, err := a.session(ctx, api.ScopeFilesRead)
	if err != nil {
		return err
	}
	at, err := s.Resolve(ctx, path)
	if err != nil {
		return err
	}
	nodes := []*remote.Node{at}
	if at == nil || at.IsDir() {
		if nodes, err = s.Children(ctx, at); err != nil {
			return err
		}
	}
	slices.SortFunc(nodes, func(x, y *remote.Node) int {
		return strings.Compare(x.Name()+x.ID.String(), y.Name()+y.ID.String())
	})
	items := []listItem{}
	for _, n := range nodes {
		items = append(items, newListItem(n))
	}
	if *asJSON {
		return a.writeJSON(items)
	}
	w := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for i, item := range items {
		name := term.Clean(nodes[i].Name())
		if nodes[i].IsDir() {
			name += "/"
		}
		if item.Error != "" && item.Name != "" {
			name += " [damaged]"
		}
		if !*long {
			fmt.Fprintln(w, name)
			continue
		}
		size, modified := "-", "-"
		if item.Size != nil {
			size = formatSize(*item.Size)
		}
		if t := localfs.ModTime(item.Modified); !t.IsZero() {
			modified = t.Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", item.ID, size, modified, name)
	}
	return w.Flush()
}

func (a *App) mkdir(ctx context.Context, args []string) error {
	fs := newFlags("mkdir")
	parents := fs.Bool("p", false, "create missing parents and accept an existing folder")
	args, err := a.parse(fs, "<remote path>", 1, 1, args)
	if err != nil {
		return err
	}
	start, names, err := remote.SplitPath(args[0])
	if err != nil {
		return &usageError{err.Error()}
	}
	if len(names) == 0 {
		return usagef("the path does not name a new folder")
	}
	s, err := a.session(ctx, api.ScopeFilesRead, api.ScopeFoldersWrite)
	if err != nil {
		return err
	}
	var at *remote.Node
	if start != nil {
		if at, err = s.NodeByID(ctx, *start); err != nil {
			return err
		}
		if !at.IsDir() {
			return &remote.NotFoundError{Path: args[0]}
		}
	}
	for i, name := range names {
		children, err := s.Children(ctx, at)
		if err != nil {
			return err
		}
		next, err := remote.Find(children, args[0], name)
		_, missing := errors.AsType[*remote.NotFoundError](err)
		last := i == len(names)-1
		switch {
		case missing && (last || *parents):
			next, err = s.CreateFolder(ctx, at, name)
		case err == nil && ((last && !*parents) || !next.IsDir()):
			err = fmt.Errorf("%s %w", term.Clean(name), errExists)
		}
		if err != nil {
			return err
		}
		at = next
	}
	return nil
}

func (a *App) rename(ctx context.Context, args []string) error {
	args, err := a.parse(newFlags("rename"), "<remote path> <new name | new remote path>", 2, 2, args)
	if err != nil {
		return err
	}
	s, err := a.session(ctx, api.ScopeFilesRead)
	if err != nil {
		return err
	}
	n, err := s.Resolve(ctx, args[0])
	if err != nil {
		return err
	}
	if n == nil {
		return usagef("the root cannot be renamed")
	}
	scope := api.ScopeFilesWrite
	if n.IsDir() {
		scope = api.ScopeFoldersWrite
	}
	if !s.Me.HasScope(scope) {
		return &api.Error{Status: 403, Code: "insufficient_scope", Message: "the API token lacks the scope " + scope}
	}
	name, move := args[1], strings.HasPrefix(args[1], "/") || strings.HasPrefix(args[1], "id:")
	var parent *remote.Node
	if move {
		if parent, name, err = s.ResolveParent(ctx, args[1]); err != nil {
			return err
		}
	} else if n.ParentID != nil {
		if parent, err = s.NodeByID(ctx, *n.ParentID); err != nil {
			return err
		}
	}
	siblings, err := s.Children(ctx, parent)
	if err != nil {
		return err
	}
	for _, other := range siblings {
		if other.Err == nil && other.Meta.Name == name && other.ID != n.ID {
			return fmt.Errorf("%s %w", term.Clean(args[1]), errExists)
		}
	}
	_, err = s.Rename(ctx, n, name, move, parent)
	return err
}

func (a *App) rm(ctx context.Context, args []string) error {
	fs := newFlags("rm")
	recursive := fs.Bool("r", false, "allow removing folders with everything in them")
	permanent := fs.Bool("permanent", false, "delete forever instead of moving to the trash")
	yes := fs.Bool("yes", false, "do not ask before deleting forever")
	paths, err := a.parse(fs, "<remote path>...", 1, -1, args)
	if err != nil {
		return err
	}
	s, err := a.session(ctx, api.ScopeFilesRead, api.ScopeFilesDelete)
	if err != nil {
		return err
	}
	var nodes []*remote.Node
	for _, path := range paths {
		n, err := s.Resolve(ctx, path)
		if err != nil {
			return err
		}
		if n == nil {
			return usagef("the root cannot be removed")
		}
		if n.IsDir() && !*recursive {
			return usagef("%s is a folder; use -r", path)
		}
		nodes = append(nodes, n)
	}
	if *permanent && !*yes {
		for _, n := range nodes {
			fmt.Fprintln(a.Stderr, "  "+term.Clean(n.Name()))
		}
		ok, err := a.confirm(ctx, fmt.Sprintf("Delete %d item(s) forever, including everything in folders?", len(nodes)))
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("nothing was deleted")
		}
	}
	for i, n := range nodes {
		if n.TrashedAt == nil {
			if err := s.Client.Trash(ctx, n.ID); err != nil {
				return fmt.Errorf("%s: %w", term.Clean(paths[i]), err)
			}
		}
		if *permanent {
			if err := s.Client.DeletePermanently(ctx, n.ID); err != nil {
				return fmt.Errorf("%s: %w", term.Clean(paths[i]), err)
			}
		}
	}
	return nil
}

func (a *App) sync(ctx context.Context, args []string) error {
	fs := newFlags("sync")
	dryRun := fs.Bool("dry-run", false, "show what would happen without changing anything")
	mass := fs.Bool("allow-mass-delete", false, "allow an unusually large number of deletions")
	maxDelete := fs.Int("max-delete", syncer.DefaultMaxDelete, "largest number of deletions per side without --allow-mass-delete")
	discard := fs.Bool("discard-replaced", false, "do not keep replaced remote versions in the trash")
	var emptied []string
	fs.Func("allow-empty", "accept that this `folder`, relative to the local folder, is empty now (repeatable)", func(s string) error {
		dir := filepath.Clean(s)
		if !filepath.IsLocal(s) || dir == "." {
			return errors.New("name one folder below the local folder")
		}
		emptied = append(emptied, filepath.ToSlash(dir))
		return nil
	})
	args, err := a.parse(fs, "<local folder> <remote folder>", 2, 2, args)
	if err != nil {
		return err
	}
	if info, err := os.Stat(args[0]); err != nil {
		return err
	} else if !info.IsDir() {
		return usagef("%s is not a folder", args[0])
	}
	scopes := []string{api.ScopeFilesRead}
	if !*dryRun {
		scopes = append(scopes, api.ScopeFilesWrite, api.ScopeFoldersWrite, api.ScopeFilesDelete)
	}
	s, err := a.session(ctx, scopes...)
	if err != nil {
		return err
	}
	top, err := s.Resolve(ctx, args[1])
	if err != nil {
		return err
	}
	if top != nil && (!top.IsDir() || top.TrashedAt != nil) {
		return usagef("%s is not a remote folder", args[1])
	}
	result, err := syncer.Run(ctx, s, syncer.Options{
		Local: args[0], Remote: top, DryRun: *dryRun, AllowMassDelete: *mass, MaxDelete: *maxDelete, AllowEmpty: emptied, DiscardReplaced: *discard,
		FoldCase: a.FoldCase, Now: a.Now, Log: func(m string) { a.printf("%s", m) }, Warn: a.warn,
	})
	if err != nil {
		return err
	}
	a.printf("%d change(s), %d conflict(s), %d skipped, %d failed", result.Changes, result.Conflicts, result.Notices, result.Failures)
	if result.Failures > 0 {
		return &partialError{failed: result.Failures, quota: result.QuotaExceeded}
	}
	return nil
}

// absolute resolves the folder but not the last component, so a symbolic link stays visible.
func absolute(path string) (dir, name string, err error) {
	path, err = filepath.Abs(path)
	return filepath.Dir(path), filepath.Base(path), err
}

func elapsed(start time.Time) string { return time.Since(start).Round(100 * time.Millisecond).String() }
