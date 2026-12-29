package syncer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/localfs"
	"pavilion/cli/internal/remote"
	"pavilion/cli/internal/store"
	"pavilion/cli/internal/term"
)

// TrashDir receives local files that were deleted or replaced remotely.
const TrashDir = localfs.ReservedPrefix + "trash"

// DefaultMaxDelete is the number of deletions on one side that always needs a confirmation.
const DefaultMaxDelete = 25

// errNotRenamed means that a new file only got the inode of an old one.
var errNotRenamed = errors.New("not a renamed file")

var errChangedLocally = errors.New("changed locally during the sync; the next run will handle it")

// GuardError stops a run before its deletions; Override names the flag that allows them.
type GuardError struct {
	Message, Override string
	// Later means that earlier passes of the run may have changed or deleted something.
	Later bool
}

func (e *GuardError) Error() string {
	stopped := ". The sync stopped before deleting anything. Check"
	if e.Later {
		stopped = ". Earlier changes of this run are complete, but the sync stopped before these deletions. Check"
	}
	return e.Message + stopped + " both folders; if this is intended, repeat with " + e.Override
}

type Options struct {
	Local           string
	Remote          *remote.Node
	DryRun          bool
	AllowMassDelete bool
	MaxDelete       int
	// AllowEmpty lists folders, relative to Local, whose emptiness is intended.
	AllowEmpty      []string
	DiscardReplaced bool
	FoldCase        bool
	Now             func() time.Time
	Log             func(string)
	Warn            func(string)
}

type Result struct {
	Changes, Conflicts, Notices, Failures int
	// QuotaExceeded is set when at least one failure was caused by the quota or the limit for one file.
	QuotaExceeded bool
}

// maxPasses bounds how often a run plans again after the remote side changed underneath it.
const maxPasses = 3

// nestedGuard is how many deletions below a folder that became empty stop the run.
const nestedGuard = 3

const (
	minSavePause = 2 * time.Second
	maxSavePause = 10 * time.Second
)

type runner struct {
	s      *remote.Session
	opts   Options
	root   *os.Root
	state  *stateFile
	remote *remoteView
	trash  string
	saved  time.Time
	// pause is how long to wait after a save before the next one.
	pause   time.Duration
	result  Result
	folders map[string]*remote.Node
	// dirty holds folders whose names must be durable before the state may mention them.
	dirty   map[string]bool
	syncDir func(*os.Root, string) error

	notices    map[string]bool
	notRenames map[string]bool
	// again asks for another pass; finalPass turns such cases into failures.
	again, finalPass bool
	later            bool
}

// Run synchronizes once; a returned error means that the run stopped early.
func Run(ctx context.Context, s *remote.Session, o Options) (Result, error) {
	local, err := filepath.Abs(o.Local)
	if err == nil {
		local, err = filepath.EvalSymlinks(local)
	}
	if err != nil {
		return Result{}, err
	}
	if s.Dir.Contains(local) {
		return Result{}, errors.New("the pavilion configuration folder cannot be synchronized")
	}
	lock, err := s.Dir.Lock(hashName(local) + ".lock")
	if errors.Is(err, store.ErrLocked) {
		return Result{}, errors.New("another sync of this folder is running")
	}
	if err != nil {
		return Result{}, err
	}
	defer lock.Close()
	root, err := os.OpenRoot(local)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()

	remoteID := "root"
	if o.Remote != nil {
		remoteID = o.Remote.ID.String()
	}
	state, err := loadState(s.Dir, s.Me.User.ID, local, remoteID)
	if err != nil {
		return Result{}, err
	}
	r := &runner{
		s: s, opts: o, root: root, state: state, saved: time.Now(), pause: minSavePause, syncDir: localfs.SyncDir,
		dirty: map[string]bool{}, notices: map[string]bool{}, notRenames: map[string]bool{},
	}
	if state.TempOwner == (crypto.ID{}) && !o.DryRun {
		state.TempOwner = crypto.NewID()
		if err := r.save(); err != nil {
			return Result{}, err
		}
	}
	for pass := 1; ; pass++ {
		r.again, r.finalPass, r.later = false, pass >= maxPasses, pass > 1
		err := r.pass(ctx)
		if o.DryRun {
			return r.result, err
		}
		if err = errors.Join(err, r.save()); err != nil || !r.again {
			return r.result, err
		}
	}
}

func (r *runner) pass(ctx context.Context) error {
	local, err := scanLocal(r.root, r.s.Dir.Is, r.state.TempOwner)
	if err != nil {
		return err
	}
	if !r.opts.DryRun {
		// The lock on this folder guarantees that no running sync still uses them.
		for _, p := range local.leftovers {
			r.root.Remove(p)
		}
	}
	tree, err := r.s.Tree(ctx)
	if err != nil {
		return err
	}
	if top := r.opts.Remote; top != nil && !tree.IsLive(top.ID) {
		return errors.New("the remote folder is in the trash or was deleted")
	}
	copies, err := r.finishCopies(ctx, tree)
	if err != nil {
		return err
	}
	r.remote = scanRemote(tree, r.opts.Remote, r.opts.FoldCase, copies)
	r.trash = path.Join(TrashDir, r.opts.Now().UTC().Format("20060102-150405.000"))
	if r.opts.FoldCase {
		adoptSpelling(r.state.Entries, local, r.remote)
	}
	r.folders = map[string]*remote.Node{".": r.opts.Remote}
	for p, item := range r.remote.items {
		if item.Dir {
			r.folders[p] = item.Node
		}
	}
	plan := buildPlan(r.state.Entries, local, r.remote, r.notRenames)
	for _, n := range plan.notices {
		if !r.notices[n] {
			r.notices[n] = true
			r.opts.Warn("skipped: " + term.Clean(n))
		}
	}
	r.result.Notices = len(r.notices)
	if err := r.guard(plan, local); err != nil {
		err.Later = r.later
		return err
	}
	if !r.opts.DryRun {
		return r.execute(ctx, plan.actions)
	}
	for _, a := range plan.actions {
		if !a.silent() {
			r.opts.Log("would " + term.Clean(a.String()))
			r.result.Changes++
		}
	}
	return nil
}

// save makes every rename durable first; otherwise a power loss could leave old files that look like new changes.
func (r *runner) save() error {
	start := time.Now()
	defer func() {
		r.saved = time.Now()
		r.pause = savePause(r.saved.Sub(start))
	}()
	for dir := range r.dirty {
		if err := r.syncDir(r.root, dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the sync state was not saved: %w", err)
		}
	}
	clear(r.dirty)
	return r.state.save(r.s.Dir)
}

// savePause aims at 5% of the run, because every save writes the whole state, but limits what a crash can lose.
func savePause(took time.Duration) time.Duration {
	return min(max(minSavePause, 20*took), maxSavePause)
}

// touch marks the folders that hold p, which may themselves be new.
func (r *runner) touch(p string) {
	for p != "." {
		p = path.Dir(p)
		r.dirty[p] = true
	}
}

func (r *runner) set(p string, e Entry) {
	r.touch(p)
	r.state.Entries[p] = e
}

func (r *runner) drop(p string) {
	r.touch(p)
	delete(r.state.Entries, p)
}

func (r *runner) guard(p plan, local *localView) *GuardError {
	if r.opts.AllowMassDelete {
		return nil
	}
	const mass = "--allow-mass-delete"
	exempt := r.exemptFolders(local)
	missing := slices.DeleteFunc(slices.Clone(p.missing), exempt)
	if len(missing) > 0 && len(local.items)+len(local.blocked) == 0 {
		return &GuardError{Message: "the local folder is empty but was not after the last sync; is a disk not mounted?", Override: mass}
	}
	if len(p.localDeletes) > 0 && len(r.remote.items)+len(r.remote.blocked)+len(r.remote.blockedIDs) == 0 {
		return &GuardError{Message: "the remote folder is empty but was not after the last sync", Override: mass}
	}
	if dir := emptiedFolder(r.state.Entries, local, missing); dir != "" {
		return &GuardError{Message: "the local folder " + dir + " is empty but was not after the last sync; is a disk not mounted?", Override: fmt.Sprintf("--allow-empty %q", dir)}
	}
	known := 0
	for q := range r.state.Entries {
		if !exempt(q) {
			known++
		}
	}
	remoteDeletes := slices.DeleteFunc(slices.Clone(p.remoteDeletes), exempt)
	for side, n := range map[string]int{"local": len(p.localDeletes), "remote": len(remoteDeletes)} {
		if n > r.opts.MaxDelete || (n > 3 && n*2 > known) {
			return &GuardError{Message: fmt.Sprintf("this sync would delete %d of %d known items on the %s side", n, known, side), Override: mass}
		}
	}
	return nil
}

// exemptFolders recognizes paths below folders that the user named and that really hold no files.
func (r *runner) exemptFolders(local *localView) func(string) bool {
	holds := func(dir string) bool {
		for q, l := range local.items {
			if !l.Dir && isBelow(q, dir) {
				return true
			}
		}
		for q := range local.blocked {
			if isBelow(q, dir) {
				return true
			}
		}
		return false
	}
	empty := slices.DeleteFunc(slices.Clone(r.opts.AllowEmpty), holds)
	return func(q string) bool {
		return slices.ContainsFunc(empty, func(dir string) bool { return q == dir || isBelow(q, dir) })
	}
}

func isBelow(q, dir string) bool { return strings.HasPrefix(q, dir+"/") }

// emptiedFolder finds a folder that still exists but lost everything that was known in it.
func emptiedFolder(base map[string]Entry, local *localView, missing []string) string {
	filled, lost := map[string]bool{}, map[string]int{}
	mark := func(p string) {
		for p = path.Dir(p); p != "." && !filled[p]; p = path.Dir(p) {
			filled[p] = true
		}
	}
	for p := range local.items {
		mark(p)
	}
	for p := range local.blocked {
		mark(p)
	}
	for _, p := range missing {
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			lost[dir]++
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(lost)) {
		if l := local.items[dir]; l != nil && l.Dir && base[dir].Dir && !filled[dir] && lost[dir] >= nestedGuard {
			return dir
		}
	}
	return ""
}

func (r *runner) execute(ctx context.Context, actions []action) error {
	for _, a := range actions {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := r.perform(ctx, a)
		switch {
		case err == nil:
			if !a.silent() {
				r.result.Changes++
			}
		case ctx.Err() != nil:
			return ctx.Err()
		case isFatal(err):
			return fmt.Errorf("%s: %w", term.Clean(a.path), err)
		case errors.Is(err, errNotRenamed) || (errors.Is(err, remote.ErrRemoteChanged) && !r.finalPass):
			r.again = true
		default:
			r.result.Failures++
			r.result.QuotaExceeded = r.result.QuotaExceeded || api.IsCode(err, "quota_exceeded") || api.IsCode(err, "too_large")
			r.opts.Warn("failed: " + term.Clean(a.String()+": "+err.Error()))
		}
		// Equal files are recognized again without their entries, but a deletion made after a crash would be undone.
		if time.Since(r.saved) > r.pause {
			if err := r.save(); err != nil {
				return err
			}
		}
	}
	return nil
}

func isFatal(err error) bool {
	if e, ok := errors.AsType[*api.Error](err); ok {
		switch e.Code {
		case "unauthorized", "forbidden", "external_api_disabled", "insufficient_scope", "device_required", "rate_limited":
			return true
		}
		return e.Status >= 500
	}
	_, network := errors.AsType[*api.NetworkError](err)
	return network
}

func (r *runner) perform(ctx context.Context, a action) error {
	if !a.silent() && a.kind != compare && a.kind != verify && a.kind != renameRemote {
		r.opts.Log(term.Clean(a.String()))
	}
	switch a.kind {
	case adopt:
		r.set(a.path, Entry{Dir: true, NodeID: a.remote.Node.ID})
		return nil
	case forget:
		r.drop(a.path)
		return nil
	case mkdirLocal:
		if err := localfs.MakeDirs(r.root, a.path); err != nil {
			return err
		}
		r.set(a.path, Entry{Dir: true, NodeID: a.remote.Node.ID})
		return nil
	case mkdirRemote:
		_, err := r.remoteFolder(ctx, a.path)
		return err
	case renameLocal:
		return r.renameLocal(a)
	case renameRemote:
		return r.renameRemote(ctx, a)
	case uploadNew:
		return r.upload(ctx, a.path, a.local, nil)
	case uploadChange:
		return r.upload(ctx, a.path, a.local, a.remote.Node)
	case downloadNew, downloadChange:
		return r.download(ctx, a.path, a.local, nil, a.remote.Node)
	case compare, verify:
		return r.compare(ctx, a)
	case trashLocal:
		if err := r.moveToTrash(a.path, a.local); err != nil {
			return err
		}
		r.drop(a.path)
		return nil
	case rmdirLocal:
		// This fails on a folder that is not empty, which protects ignored and new files.
		if err := localfs.RemoveDir(r.root, a.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		r.drop(a.path)
		return nil
	case trashRemote:
		return r.trashRemote(ctx, a)
	case trashRemoteFolder:
		return r.trashRemoteFolder(ctx, a)
	}
	return fmt.Errorf("unknown action %d", a.kind)
}

func (r *runner) record(p string, l *localItem, n *remote.Node) {
	content := n.Content.ID
	r.set(p, Entry{NodeID: n.ID, ContentID: &content, Size: l.Size, Modified: l.Modified, Changed: l.Changed, Inode: l.Inode, Birth: localfs.BirthTime(r.root, p)})
}

// moved reads the change time again, because every rename sets it.
func (r *runner) moved(p string, l *localItem) *localItem {
	if info, err := r.root.Lstat(p); err == nil {
		now, want := newLocalItem(info), *l
		if want.Changed = now.Changed; *now == want {
			return now
		}
	}
	return l
}

// unchanged fails if the local item no longer looks as it did during the scan; nil means absent.
func (r *runner) unchanged(p string, want *localItem) error {
	info, err := r.root.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) && want == nil {
		return nil
	}
	if err != nil {
		return err
	}
	if want == nil || info.IsDir() || !info.Mode().IsRegular() || *newLocalItem(info) != *want {
		return errChangedLocally
	}
	return nil
}

func (r *runner) remoteFolder(ctx context.Context, p string) (*remote.Node, error) {
	if n, ok := r.folders[p]; ok {
		return n, nil
	}
	parent, err := r.remoteFolder(ctx, path.Dir(p))
	if err != nil {
		return nil, err
	}
	n, err := r.s.CreateFolder(ctx, parent, path.Base(p))
	if err != nil {
		return nil, err
	}
	r.folders[p] = n
	r.set(p, Entry{Dir: true, NodeID: n.ID})
	return n, nil
}

func (r *runner) renameLocal(a action) error {
	if err := r.unchanged(a.path, a.local); err != nil {
		return err
	}
	if err := localfs.MakeDirs(r.root, path.Dir(a.to)); err != nil {
		return err
	}
	if err := localfs.MoveNew(r.root, a.path, a.to); err != nil {
		return err
	}
	// Later actions for the same file compare it with this item.
	before := a.local.Changed
	*a.local = *r.moved(a.to, a.local)
	e := r.state.Entries[a.path]
	if e.Changed == before {
		e.Changed = a.local.Changed
	}
	r.set(a.to, e)
	r.drop(a.path)
	return nil
}

func (r *runner) renameRemote(ctx context.Context, a action) error {
	if err := r.checkRenamed(ctx, a); err != nil {
		return err
	}
	r.opts.Log(term.Clean(a.String()))
	parent, err := r.remoteFolder(ctx, path.Dir(a.to))
	if err != nil {
		return err
	}
	n, err := r.s.Rename(ctx, a.remote.Node, path.Base(a.to), path.Dir(a.path) != path.Dir(a.to), parent)
	if err != nil {
		return err
	}
	// Later actions for the same file need the new revision.
	*a.remote.Node = *n
	e := r.state.Entries[a.path]
	e.Changed = a.local.Changed
	r.set(a.to, e)
	r.drop(a.path)
	return nil
}

// checkRenamed relies on the creation time of the inode and compares contents only without it.
func (r *runner) checkRenamed(ctx context.Context, a action) error {
	birth := localfs.BirthTime(r.root, a.to)
	same := birth == a.birth
	if birth == 0 || a.birth == 0 {
		var err error
		if same, err = r.equal(ctx, a.to, a.local, a.remote.Node); err != nil {
			return err
		}
	}
	if !same {
		r.notRenames[a.to] = true
		return errNotRenamed
	}
	return nil
}

func (r *runner) upload(ctx context.Context, p string, want *localItem, replace *remote.Node) error {
	parent, err := r.remoteFolder(ctx, path.Dir(p))
	if err != nil {
		return err
	}
	// The path may have become a symbolic link or special file since the scan.
	info, err := r.root.Lstat(p)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errChangedLocally
	}
	f, err := r.root.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	source := filepath.Join(r.state.Local, filepath.FromSlash(p))
	target := remote.Target{Parent: parent, Name: path.Base(p), Replace: replace}
	if replace != nil && !r.opts.DiscardReplaced {
		target.BeforeCommit = func(ctx context.Context) error { return r.preserve(ctx, replace) }
	}
	n, info, err := r.s.Upload(ctx, f, source, target)
	if err != nil {
		if replace != nil {
			err = r.uploadFailed(ctx, replace.ID, err)
		}
		return err
	}
	// Best effort: a power loss must not remove a new file that the state lists as synchronized.
	f.Sync()
	older := info.ModTime().UnixNano() < r.state.Entries[p].Modified
	r.record(p, newLocalItem(info), n)
	if replace != nil {
		if err := r.trashCopy(ctx, replace.ID); err != nil {
			return err
		}
		if older {
			where := "is in the trash"
			if r.opts.DiscardReplaced {
				where = "was discarded"
			}
			r.opts.Warn("notice: " + term.Clean(p) + " was older than at the last sync; the replaced remote version " + where)
		}
	}
	return nil
}

func (r *runner) fetch(ctx context.Context, p string, mode *fs.FileMode, n *remote.Node) (*localfs.Temp, error) {
	dir := path.Dir(p)
	if err := localfs.MakeDirs(r.root, dir); err != nil {
		return nil, err
	}
	options := localfs.TempOptions{Modified: localfs.ModTime(n.Meta.Modified), Mode: mode, Owner: r.state.TempOwner}
	return localfs.WriteTemp(r.root, dir, options, func(w io.Writer) error { return r.read(ctx, n, w) })
}

// read reports a file that was replaced or deleted during the transfer as a remote change, which is planned again.
func (r *runner) read(ctx context.Context, n *remote.Node, w io.Writer) error {
	err := r.s.WriteContent(ctx, n, w)
	if api.IsCode(err, "not_found") {
		return fmt.Errorf("%w (%v)", remote.ErrRemoteChanged, err)
	}
	return err
}

// download fetches and verifies the whole file before the old version moves to the local trash.
func (r *runner) download(ctx context.Context, p string, old *localItem, mode *fs.FileMode, n *remote.Node) error {
	if old != nil {
		info, err := r.root.Lstat(p)
		if err != nil {
			return err
		}
		mode = new(info.Mode())
	}
	t, err := r.fetch(ctx, p, mode, n)
	if err != nil {
		return err
	}
	defer t.Discard()
	if old != nil {
		if err := r.moveToTrash(p, old); err != nil {
			return err
		}
	}
	if err := t.Publish(p); err != nil {
		return err
	}
	r.record(p, r.moved(p, newLocalItem(t.Info)), n)
	return nil
}

func (r *runner) moveToTrash(p string, want *localItem) error {
	if err := r.unchanged(p, want); err != nil {
		return err
	}
	if err := r.root.Mkdir(TrashDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	dst := path.Join(r.trash, p)
	if err := localfs.MakeDirs(r.root, path.Dir(dst)); err != nil {
		return err
	}
	r.touch(p)
	r.touch(dst)
	if err := localfs.MoveNew(r.root, p, dst); errors.Is(err, syscall.EXDEV) {
		return errors.New("it is on another file system than the local trash; synchronize that folder separately")
	} else if err != nil {
		return err
	}
	// A write that slipped in before the move is detected here and undone.
	after := *want
	after.Changed = r.moved(dst, want).Changed
	if err := r.unchanged(dst, &after); err != nil {
		return errors.Join(err, localfs.MoveNew(r.root, dst, p))
	}
	return nil
}

var errDifferent = errors.New("contents differ")

// comparer fails as soon as the written bytes differ from those read from r.
type comparer struct{ r io.Reader }

func (c comparer) Write(p []byte) (int, error) {
	buf := make([]byte, len(p))
	if _, err := io.ReadFull(c.r, buf); err != nil || !bytes.Equal(buf, p) {
		return 0, errDifferent
	}
	return len(p), nil
}

func (r *runner) equal(ctx context.Context, p string, l *localItem, n *remote.Node) (bool, error) {
	size, err := n.PlaintextSize()
	if err != nil || size != l.Size {
		return false, err
	}
	f, err := r.root.Open(p)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := r.read(ctx, n, comparer{f}); errors.Is(err, errDifferent) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, r.unchanged(p, l)
}

func (r *runner) compare(ctx context.Context, a action) error {
	same, err := r.equal(ctx, a.path, a.local, a.remote.Node)
	if err != nil {
		return err
	}
	if same {
		r.record(a.path, a.local, a.remote.Node)
		r.result.Changes--
		return nil
	}
	if a.kind == verify {
		r.opts.Log("upload changed " + term.Clean(a.path))
		return r.upload(ctx, a.path, a.local, a.remote.Node)
	}
	return r.conflict(ctx, a)
}

// conflict renames the local copy first, so an interruption leaves two ordinary new files.
func (r *runner) conflict(ctx context.Context, a action) error {
	if err := r.unchanged(a.path, a.local); err != nil {
		return err
	}
	info, err := r.root.Lstat(a.path)
	if err != nil {
		return err
	}
	stamp := r.opts.Now().Format("2006-01-02 150405")
	for i := 1; ; i++ {
		name := conflictName(path.Base(a.path), stamp, i)
		to := path.Join(path.Dir(a.path), name)
		if r.remote.items[to] != nil || r.remote.blocked[to] != "" {
			continue
		}
		err := localfs.MoveNew(r.root, a.path, to)
		if errors.Is(err, localfs.ErrExists) && i < 100 {
			continue
		}
		if err != nil {
			return err
		}
		r.touch(to)
		r.result.Conflicts++
		r.opts.Warn("conflict: " + term.Clean(a.path) + " differs on both sides; the local version is now " + term.Clean(name))
		if err := r.download(ctx, a.path, nil, new(info.Mode()), a.remote.Node); err != nil {
			return err
		}
		return r.upload(ctx, to, a.local, nil)
	}
}

func conflictName(name, stamp string, n int) string {
	if n > 1 {
		stamp = fmt.Sprintf("%s %d", stamp, n)
	}
	return labelledName(name, "conflict "+stamp)
}

// labelledName inserts a label before the extension and stays within common name limits.
func labelledName(name, label string) string {
	ext := path.Ext(name)
	if ext == name || len(ext) > 32 {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	suffix := " (" + label + ")"
	// Most filesystems limit names to 255 bytes.
	for len(stem)+len(suffix)+len(ext) > 255 {
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	return stem + suffix + ext
}

func (r *runner) trashRemote(ctx context.Context, a action) error {
	n, err := r.s.Client.Node(ctx, a.remote.Node.ID)
	if api.IsCode(err, "not_found") || api.IsCode(err, "gone") || (err == nil && n.TrashedAt != nil) {
		r.drop(a.path)
		return nil
	}
	if err != nil {
		return err
	}
	if n.Revision != a.remote.Node.Revision || n.Content == nil || n.Content.ID != a.remote.Node.Content.ID {
		return remote.ErrRemoteChanged
	}
	if _, err := r.root.Lstat(a.path); !errors.Is(err, fs.ErrNotExist) {
		return errChangedLocally
	}
	if err := r.s.Client.Trash(ctx, n.ID); err != nil {
		return err
	}
	r.drop(a.path)
	return nil
}

// trashRemoteFolder trashes a folder as one unit, but only if it still holds exactly what was planned.
func (r *runner) trashRemoteFolder(ctx context.Context, a action) error {
	folder, err := r.s.Client.Node(ctx, a.remote.Node.ID)
	if isGone(err) {
		return remote.ErrRemoteChanged
	}
	if err != nil {
		return err
	}
	if folder.Revision != a.remote.Node.Revision || folder.TrashedAt != nil {
		return remote.ErrRemoteChanged
	}
	tree, err := r.s.Tree(ctx)
	if err != nil {
		return err
	}
	now := map[crypto.ID]*remote.Node{}
	var collect func(*remote.Node)
	collect = func(folder *remote.Node) {
		for _, n := range tree.Below(folder) {
			now[n.ID] = n
			collect(n)
		}
	}
	collect(a.remote.Node)
	if len(now) != len(a.subtree) {
		return remote.ErrRemoteChanged
	}
	for id, planned := range a.subtree {
		if n := now[id]; n == nil || n.Revision != planned.Node.Revision {
			return remote.ErrRemoteChanged
		}
	}
	if _, err := r.root.Lstat(a.path); !errors.Is(err, fs.ErrNotExist) {
		return errChangedLocally
	}
	if err := r.s.Client.Trash(ctx, a.remote.Node.ID); err != nil {
		return err
	}
	maps.DeleteFunc(r.state.Entries, func(p string, _ Entry) bool {
		return p == a.path || strings.HasPrefix(p, a.path+"/")
	})
	return nil
}
