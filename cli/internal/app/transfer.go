package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/localfs"
	"pavilion/cli/internal/remote"
	"pavilion/cli/internal/term"
)

// transfer collects failures so that one bad file does not stop a whole folder.
type transfer struct {
	a         *App
	s         *remote.Session
	overwrite bool
	failed    int
	first     error
	// stopped is the error that ended the whole transfer.
	stopped error
}

func (t *transfer) fail(ctx context.Context, what string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The folders above the item only pass the error on.
	if t.stopped != nil {
		return t.stopped
	}
	if stopsTransfer(err) {
		if t.failed == 1 {
			t.a.warn(t.first.Error())
		}
		t.stopped = fmt.Errorf("%s: %w", what, err)
		return t.stopped
	}
	t.failed++
	if t.first == nil {
		t.first = fmt.Errorf("%s: %w", what, err)
	} else if t.failed == 2 {
		t.a.warn(t.first.Error())
	}
	if t.failed > 1 {
		t.a.warn(what + ": " + err.Error())
	}
	return nil
}

func stopsTransfer(err error) bool {
	if e, ok := errors.AsType[*api.Error](err); ok {
		return e.Status == 401 || e.Status == 403 || e.Status == 429 || e.Status >= 500 || e.Code == "quota_exceeded"
	}
	_, network := errors.AsType[*api.NetworkError](err)
	return network
}

// result returns a single failure as it is, because it carries the right exit code.
func (t *transfer) result(err error) error {
	if err != nil || t.failed == 0 {
		return err
	}
	if t.failed == 1 {
		return t.first
	}
	return &partialError{failed: t.failed}
}

func (a *App) upload(ctx context.Context, args []string) error {
	fs := newFlags("upload")
	recursive := fs.Bool("r", false, "upload folders with everything in them")
	overwrite := fs.Bool("overwrite", false, "replace the content of existing remote files; the old version is not kept")
	args, err := a.parse(fs, "<local path>... <remote folder>", 2, -1, args)
	if err != nil {
		return err
	}
	sources, target := args[:len(args)-1], args[len(args)-1]
	scopes := []string{api.ScopeFilesRead, api.ScopeFilesWrite}
	byName := map[string]string{}
	for _, source := range sources {
		_, name, err := absolute(source)
		if err != nil {
			return err
		}
		if other, taken := byName[name]; taken {
			return usagef("%s and %s would get the same remote name; upload them separately", other, source)
		}
		byName[name] = source
		info, err := os.Stat(source)
		if err != nil {
			return err
		}
		if info.IsDir() {
			if !*recursive {
				return usagef("%s is a folder; use -r", source)
			}
			scopes = append(scopes, api.ScopeFoldersWrite)
		}
	}
	s, err := a.session(ctx, scopes...)
	if err != nil {
		return err
	}
	folder, err := s.Resolve(ctx, target)
	if err != nil {
		return err
	}
	if folder != nil && !folder.IsDir() {
		return usagef("%s is not a remote folder", target)
	}
	children, err := s.Children(ctx, folder)
	if err != nil {
		return err
	}
	t := &transfer{a: a, s: s, overwrite: *overwrite}
	for _, source := range sources {
		// The source itself may be a symbolic link, but links inside a folder are skipped.
		resolved, err := filepath.EvalSymlinks(source)
		if err != nil {
			return err
		}
		_, name, err := absolute(source)
		if err != nil {
			return err
		}
		if resolved, err = filepath.Abs(resolved); err != nil {
			return err
		}
		if err := t.upload(ctx, resolved, name, folder, children); err != nil {
			return err
		}
	}
	return t.result(nil)
}

func (t *transfer) upload(ctx context.Context, source, name string, parent *remote.Node, siblings []*remote.Node) error {
	err := t.uploadItem(ctx, source, name, parent, siblings)
	if err != nil {
		return t.fail(ctx, source, err)
	}
	return nil
}

func (t *transfer) uploadItem(ctx context.Context, source, name string, parent *remote.Node, siblings []*remote.Node) error {
	existing, err := remote.Find(siblings, name, name)
	if _, missing := errors.AsType[*remote.NotFoundError](err); err != nil && !missing {
		return err
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if t.s.Dir.Contains(source) {
		return errors.New("the pavilion configuration is never uploaded")
	}
	if info.IsDir() {
		return t.uploadFolder(ctx, source, name, parent, existing)
	}
	if !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	if existing != nil {
		if existing.IsDir() {
			return fmt.Errorf("a remote folder with this name %w", errExists)
		}
		if !t.overwrite {
			return fmt.Errorf("the remote file %w; use --overwrite to replace its content; the old version is not kept", errExists)
		}
	}
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	start := time.Now()
	if _, _, err := t.s.Upload(ctx, f, source, remote.Target{Parent: parent, Name: name, Replace: existing}); err != nil {
		return err
	}
	done := "uploaded"
	if existing != nil {
		done = "replaced"
	}
	t.a.printf("%s %s (%s in %s)", done, term.Clean(name), formatSize(info.Size()), elapsed(start))
	return nil
}

func (t *transfer) uploadFolder(ctx context.Context, source, name string, parent, existing *remote.Node) error {
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	var children []*remote.Node
	switch {
	case existing == nil:
		if existing, err = t.s.CreateFolder(ctx, parent, name); err != nil {
			return err
		}
	case !existing.IsDir():
		return fmt.Errorf("a remote file with this name %w", errExists)
	default:
		if children, err = t.s.Children(ctx, existing); err != nil {
			return err
		}
	}
	for _, e := range entries {
		// The local trash and unfinished downloads of a synchronized folder stay local.
		if strings.HasPrefix(e.Name(), localfs.ReservedPrefix) {
			continue
		}
		full := filepath.Join(source, e.Name())
		if !e.IsDir() && !e.Type().IsRegular() {
			t.a.warn("skipped " + full + ": not a regular file or folder")
			continue
		}
		if err := t.upload(ctx, full, e.Name(), existing, children); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) download(ctx context.Context, args []string) error {
	fs := newFlags("download")
	recursive := fs.Bool("r", false, "download folders with everything in them")
	overwrite := fs.Bool("overwrite", false, "replace existing local files")
	args, err := a.parse(fs, "<remote path> [local path]", 1, 2, args)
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
	if n != nil && n.Err != nil {
		return n.Err
	}
	isFolder := n == nil || n.IsDir()
	if isFolder && !*recursive {
		return usagef("%s is a folder; use -r", args[0])
	}

	local := "."
	if len(args) == 2 {
		local = args[1]
	}
	dir, name, err := absolute(local)
	if err != nil {
		return err
	}
	if info, statErr := os.Stat(local); statErr == nil && info.IsDir() {
		dir = local
		if name = "."; n != nil {
			name = n.Meta.Name
			if err := localfs.CheckName(name); err != nil {
				return fmt.Errorf("%s: %w; give a local file name", term.Clean(name), err)
			}
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	t := &transfer{a: a, s: s, overwrite: *overwrite}
	if !isFolder {
		return t.downloadFile(ctx, root, ".", name, n)
	}
	tree, err := s.Tree(ctx)
	if err != nil {
		return err
	}
	if n != nil && !tree.IsLive(n.ID) {
		return fmt.Errorf("%s is in the trash; restore it first", term.Clean(n.Name()))
	}
	return t.result(t.downloadFolder(ctx, root, name, tree, n))
}

func (t *transfer) downloadFile(ctx context.Context, root *os.Root, dir, name string, n *remote.Node) error {
	dst := path.Join(dir, name)
	info, err := root.Lstat(dst)
	if err == nil && (!t.overwrite || !info.Mode().IsRegular()) {
		return fmt.Errorf("the local file %w", localfs.ErrExists)
	}
	if err != nil && !errors.Is(err, iofs.ErrNotExist) {
		return err
	}
	start := time.Now()
	options := localfs.TempOptions{Modified: localfs.ModTime(n.Meta.Modified)}
	if info != nil {
		options.Mode = new(info.Mode())
	}
	temp, err := localfs.WriteTemp(root, dir, options, func(w io.Writer) error {
		return t.s.WriteContent(ctx, n, w)
	})
	if err != nil {
		return err
	}
	if info != nil {
		err = temp.Replace(dst, info)
	} else {
		err = temp.Publish(dst)
	}
	if err == nil {
		t.a.printf("downloaded %s (%s in %s)", term.Clean(dst), formatSize(temp.Info.Size()), elapsed(start))
	}
	return err
}

func (t *transfer) downloadFolder(ctx context.Context, root *os.Root, dir string, tree *remote.Tree, folder *remote.Node) error {
	if err := localfs.MakeDirs(root, dir); err != nil {
		return t.fail(ctx, dir, err)
	}
	children := tree.Below(folder)
	folded := map[string]int{}
	for _, n := range children {
		folded[localfs.Fold(n.Name())]++
	}
	for _, n := range children {
		what := path.Join(dir, n.Name())
		err := n.Err
		if err == nil {
			err = localfs.CheckName(n.Meta.Name)
		}
		if err == nil {
			_, err = remote.Find(children, what, n.Meta.Name)
		}
		if err == nil && t.a.FoldCase && folded[localfs.Fold(n.Meta.Name)] > 1 {
			err = errors.New("another remote item has a name that this file system cannot tell apart; rename one of them")
		}
		if err == nil && n.IsDir() {
			if err := t.downloadFolder(ctx, root, what, tree, n); err != nil {
				return err
			}
			continue
		}
		if err == nil {
			err = t.downloadFile(ctx, root, dir, n.Meta.Name, n)
		}
		if err != nil {
			if err := t.fail(ctx, what, err); err != nil {
				return err
			}
		}
	}
	return nil
}
