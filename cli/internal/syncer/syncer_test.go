package syncer

import (
	"errors"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/remote"
	"pavilion/cli/internal/store"
)

func TestConflictName(t *testing.T) {
	for in, want := range map[string]string{
		"a.txt": "a (conflict S).txt", "a": "a (conflict S)", ".bashrc": ".bashrc (conflict S)", "a.tar.gz": "a.tar (conflict S).gz",
	} {
		if got := conflictName(in, "S", 1); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	long := conflictName(strings.Repeat("ż", 125)+".txt", "S", 2)
	if len(long) > 255 || !utf8.ValidString(long) || !strings.HasSuffix(long, " (conflict S 2).txt") {
		t.Fatalf("%q", long)
	}
}

func file(content byte) *remoteItem {
	return &remoteItem{Node: &remote.Node{Node: api.Node{ID: crypto.ID{content}, Kind: "file", Content: &api.Content{ID: crypto.ID{content}}}}}
}

func folder(id byte) *remoteItem {
	return &remoteItem{Dir: true, Node: &remote.Node{Node: api.Node{ID: crypto.ID{id}, Kind: "folder"}}}
}

func entry(content byte) Entry {
	id := crypto.ID{content}
	return Entry{NodeID: id, ContentID: &id, Size: 1, Modified: 1}
}

func kinds(p plan) []string {
	var out []string
	for _, a := range p.actions {
		out = append(out, a.String())
	}
	slices.Sort(out)
	return out
}

func views(local map[string]*localItem, rem map[string]*remoteItem) (*localView, *remoteView) {
	return &localView{items: local, blocked: map[string]string{}}, &remoteView{items: rem, blocked: map[string]string{}, blockedIDs: map[crypto.ID]bool{}}
}

func TestPlanKeepsUnreadableParts(t *testing.T) {
	base := map[string]Entry{"d": {Dir: true, NodeID: crypto.ID{9}}, "d/a": entry(1), "d/b": entry(2)}
	local, rem := views(map[string]*localItem{}, map[string]*remoteItem{"d": folder(9), "d/a": file(1), "d/b": file(2)})
	local.blocked["d"] = "cannot be read"
	if got := buildPlan(base, local, rem, nil); len(got.actions) != 0 || len(got.notices) != 1 {
		t.Fatalf("an unreadable folder was taken for a deletion: %q", kinds(got))
	}

	same := &localItem{Size: 1, Modified: 1}
	local, rem = views(map[string]*localItem{"d": {Dir: true}, "d/a": same, "d/b": same}, map[string]*remoteItem{"d": folder(9), "d/b": file(2)})
	rem.blockedIDs[crypto.ID{1}] = true
	if got := buildPlan(base, local, rem, nil); len(got.actions) != 0 {
		t.Fatalf("an undecryptable file was taken for a deletion: %q", kinds(got))
	}

	// The folder was deleted locally, but holds a remote item that cannot be shown.
	local, rem = views(map[string]*localItem{}, map[string]*remoteItem{"d": folder(9), "d/a": file(1), "d/b": file(2)})
	rem.keep = []string{"d"}
	for _, a := range buildPlan(base, local, rem, nil).actions {
		if a.kind == trashRemoteFolder {
			t.Fatal("a folder with an unreadable item was deleted")
		}
	}
}

func TestPlanCountsDeletionsInsideFolders(t *testing.T) {
	base := map[string]Entry{"d": {Dir: true, NodeID: crypto.ID{9}}, "d/a": entry(1), "d/b": entry(2)}
	local, rem := views(map[string]*localItem{}, map[string]*remoteItem{"d": folder(9), "d/a": file(1), "d/b": file(2)})
	p := buildPlan(base, local, rem, nil)
	if len(p.remoteDeletes) != 3 || len(p.actions) != 1 || len(p.actions[0].subtree) != 2 {
		t.Fatalf("%q deletions, %q", p.remoteDeletes, kinds(p))
	}
}

// TestPlanExhaustive checks for every combination of three files that no unknown version is deleted or replaced.
func TestPlanExhaustive(t *testing.T) {
	bases := []*Entry{nil, new(entry(1))}
	locals := []*localItem{nil, {Size: 1, Modified: 1}, {Size: 2, Modified: 2}}
	remotes := []*remoteItem{nil, file(1), file(2)}
	for _, dir := range []string{".", "d"} {
		for _, b := range bases {
			for _, l := range locals {
				for _, r := range remotes {
					base, lm, rm := map[string]Entry{}, map[string]*localItem{}, map[string]*remoteItem{}
					p := path.Join(dir, "f")
					if b != nil {
						base[p] = *b
					}
					if l != nil {
						lm[p] = l
					}
					if r != nil {
						rm[p] = r
					}
					lv, rv := views(lm, rm)
					localKnown, remoteKnown := b != nil && l != nil && l.same(*b), b != nil && r != nil && r.same(*b)
					for _, a := range buildPlan(base, lv, rv, nil).actions {
						switch a.kind {
						case trashLocal, downloadChange:
							if !localKnown {
								t.Errorf("%v would lose a local version (%v %v %v)", a, b, l, r)
							}
						case trashRemote, uploadChange:
							if !remoteKnown {
								t.Errorf("%v would lose a remote version (%v %v %v)", a, b, l, r)
							}
						}
					}
				}
			}
		}
	}
}

func TestStateIsSavedAfterFoldersAreDurable(t *testing.T) {
	dir, err := store.Open(t.TempDir() + "/config")
	if err != nil {
		t.Fatal(err)
	}
	state := &stateFile{Version: 1, Entries: map[string]Entry{}}
	name := dir.Path(stateName(state.UserID, state.Local, state.RemoteID))
	var synced []string
	boom := errors.New("boom")
	fail := boom
	r := &runner{s: &remote.Session{Dir: dir}, state: state, dirty: map[string]bool{}, syncDir: func(_ *os.Root, d string) error {
		if _, err := os.Stat(name); err == nil {
			t.Error("the state was saved before the folders were durable")
		}
		synced = append(synced, d)
		return fail
	}}
	r.set("a/b/c", entry(1))
	r.touch(".pavilion-trash/x/a/b/c")
	if err := r.save(); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if _, err := os.Stat(name); err == nil {
		t.Fatal("the state was saved although a folder was not durable")
	}
	synced, fail = nil, nil
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(synced)
	want := []string{".", ".pavilion-trash", ".pavilion-trash/x", ".pavilion-trash/x/a", ".pavilion-trash/x/a/b", "a", "a/b"}
	if !slices.Equal(synced, want) {
		t.Fatalf("synced %q", synced)
	}
	if _, err := os.Stat(name); err != nil {
		t.Fatal(err)
	}
}

func TestSavingSlowsDownWithItsCost(t *testing.T) {
	for took, want := range map[time.Duration]time.Duration{
		0: 2 * time.Second, 100 * time.Millisecond: 2 * time.Second, 250 * time.Millisecond: 5 * time.Second, time.Hour: 10 * time.Second,
	} {
		if got := savePause(took); got != want {
			t.Errorf("after %v: %v, want %v", took, got, want)
		}
	}
	dir, err := store.Open(t.TempDir() + "/config")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		saves := 0
		r := &runner{
			s: &remote.Session{Dir: dir}, state: &stateFile{Version: 1, Entries: map[string]Entry{}}, dirty: map[string]bool{},
			saved: time.Now(), pause: minSavePause, notRenames: map[string]bool{},
			opts: Options{Log: func(string) { time.Sleep(time.Second) }, Warn: func(string) {}},
			// Every save costs one second here.
			syncDir: func(*os.Root, string) error { saves++; time.Sleep(time.Second); return nil },
		}
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		r.root = root
		// Each action takes one second and leaves one folder to synchronize.
		if err := r.execute(t.Context(), slices.Repeat([]action{{kind: rmdirLocal, path: "gone"}}, 100)); err != nil {
			t.Fatal(err)
		}
		if saves < 8 || saves > 10 {
			t.Fatalf("saved %d times in 100 seconds", saves)
		}
	})
}

func TestSpellingDifferencesAreNoChanges(t *testing.T) {
	same := &localItem{Size: 1, Modified: 1}
	base := map[string]Entry{"Docs": {Dir: true, NodeID: crypto.ID{9}}, "Docs/a": entry(1), "e\u0301": entry(2)}
	local, rem := views(map[string]*localItem{"Docs": {Dir: true}, "Docs/a": same, "e\u0301": same, "Docs/new": same},
		map[string]*remoteItem{"docs": folder(9), "docs/A": file(1), "\u00e9": file(2)})
	adoptSpelling(base, local, rem)
	if got := kinds(buildPlan(base, local, rem, nil)); !slices.Equal(got, []string{"upload docs/new"}) {
		t.Fatalf("%q", got)
	}
}

func TestPlanIgnoresInodesForRemoteChanges(t *testing.T) {
	base := map[string]Entry{}
	local := map[string]*localItem{}
	for i, name := range []string{"changed", "deleted", "same"} {
		b := entry(byte(i + 1))
		b.Inode = 5
		base[name], local[name] = b, &localItem{Size: 1, Modified: 1, Inode: uint64(100 + i)}
	}
	changed := file(1)
	changed.Node.Content.ID = crypto.ID{50}
	lv, rv := views(local, map[string]*remoteItem{"changed": changed, "same": file(3)})
	want := []string{"compare, and upload if different: same", "download changed changed", "move local file to trash deleted"}
	if got := kinds(buildPlan(base, lv, rv, nil)); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestThirdSpellingOfDuplicateStaysFrozen(t *testing.T) {
	base := map[string]Entry{"Foo": entry(1)}
	local, rem := views(map[string]*localItem{"Foo": {Size: 1, Modified: 1}}, map[string]*remoteItem{})
	for i, name := range []string{"foo", "FOO"} {
		rem.blocked[name] = "duplicate"
		rem.blockedIDs[file(byte(i+1)).Node.ID] = true
	}
	adoptSpelling(base, local, rem)
	if got := kinds(buildPlan(base, local, rem, nil)); len(got) != 0 {
		t.Fatalf("plan = %q", got)
	}
}
