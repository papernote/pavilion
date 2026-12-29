package app

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/store"
)

type syncEnv struct {
	*env
	f *fakeServer
}

func setupSync(t *testing.T, files map[string]string) *syncEnv {
	e, f := setup(t)
	s := &syncEnv{e, f}
	mkdirLocal(e, "local")
	f.mkdir("remote")
	for name, content := range files {
		e.write("local/"+name, content)
	}
	if len(files) > 0 {
		s.sync()
	}
	return s
}

func (s *syncEnv) args(extra ...string) []string {
	return append([]string{"sync", s.path("local"), "/remote"}, extra...)
}

func (s *syncEnv) sync(extra ...string) output {
	s.t.Helper()
	return s.ok(s.args(extra...)...)
}

// remoteTree is the synchronized remote folder with the same keys as env.tree.
func (s *syncEnv) remoteTree() map[string]string {
	out := map[string]string{}
	for path, content := range s.f.tree() {
		if rest, ok := strings.CutPrefix(path, "remote/"); ok && rest != "" {
			out[rest] = content
		}
	}
	return out
}

// both checks both sides, and that a further run finds nothing to do.
func (s *syncEnv) both(want map[string]string) {
	s.t.Helper()
	wantTree(s.t, "local", s.tree("local"), want)
	wantTree(s.t, "remote", s.remoteTree(), want)
	if got := s.sync(); !strings.HasPrefix(got.out, "0 change(s), 0 conflict(s)") {
		s.t.Fatalf("the second run was not idle: %s", got.out)
	}
}

func (s *syncEnv) localTrash() map[string]string {
	out := map[string]string{}
	top := s.path("local/.pavilion-trash")
	filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel := filepath.ToSlash(must(filepath.Rel(top, path)))
			_, rel, _ = strings.Cut(rel, "/")
			out[rel] = string(must(os.ReadFile(path)))
		}
		return nil
	})
	return out
}

func (s *syncEnv) remove(name string) {
	s.t.Helper()
	if err := os.RemoveAll(s.path("local/" + name)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *syncEnv) modify(name, content string) {
	s.t.Helper()
	path := s.write("local/"+name, content)
	later := time.Now().Add(time.Duration(len(content)+5) * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		s.t.Fatal(err)
	}
}

func TestSyncCreatesOnBothSides(t *testing.T) {
	s := setupSync(t, nil)
	s.write("local/a/b/one", "1")
	s.write("local/empty.txt", "")
	mkdirLocal(s.env, "local/folder")
	s.f.mkdir("remote/a")
	s.f.mkdir("remote/a/c")
	s.f.put("remote/a/c/two", "2")
	want := map[string]string{"a/": "", "a/b/": "", "a/b/one": "1", "empty.txt": "", "folder/": "", "a/c/": "", "a/c/two": "2"}
	s.sync()
	s.both(want)
}

func TestSyncModifications(t *testing.T) {
	s := setupSync(t, map[string]string{"l": "1", "r": "1", "same": "1"})
	id := s.f.find("remote/l").ID
	s.modify("l", "local")
	s.f.put("remote/r", "remote")
	s.sync()
	s.both(map[string]string{"l": "local", "r": "remote", "same": "1"})
	if s.f.find("remote/l").ID != id {
		t.Fatal("the node was replaced")
	}
	wantTree(t, "local trash", s.localTrash(), map[string]string{"r": "1"})
}

func TestSyncDeletions(t *testing.T) {
	s := setupSync(t, map[string]string{"l": "l", "r": "r", "keep": "k", "keep2": "k", "keep3": "k", "ld/x": "x", "rd/y": "y"})
	s.remove("l")
	s.remove("ld")
	s.f.trash("remote/r")
	s.f.trash("remote/rd")
	s.sync()
	s.both(map[string]string{"keep": "k", "keep2": "k", "keep3": "k"})
	wantTree(t, "local trash", s.localTrash(), map[string]string{"r": "r", "rd/y": "y"})
	trashed := map[string]bool{}
	for _, n := range s.f.nodes {
		if n.TrashedAt != nil {
			trashed[s.f.name(*n)] = true
		}
	}
	if !maps.Equal(trashed, map[string]bool{"l": true, "ld": true, "r": true, "rd": true}) {
		t.Fatalf("trashed %v; a folder must go to the trash as one item", trashed)
	}
}

func TestSyncModificationBeatsDeletion(t *testing.T) {
	s := setupSync(t, map[string]string{"d/l": "1", "e/r": "1", "x": "x", "y": "y"})
	s.f.trash("remote/d")
	s.modify("d/l", "local change")
	s.remove("e")
	s.f.put("remote/e/r", "remote change")
	s.sync()
	s.both(map[string]string{"d/": "", "d/l": "local change", "e/": "", "e/r": "remote change", "x": "x", "y": "y"})
}

func TestSyncConflictKeepsBoth(t *testing.T) {
	s := setupSync(t, map[string]string{"a.txt": "1", "b": "1"})
	s.modify("a.txt", "local")
	s.f.put("remote/a.txt", "remote")
	s.modify("b", "equal")
	s.f.put("remote/b", "equal")
	got := s.sync()
	if !strings.Contains(got.out, "1 conflict(s)") {
		t.Fatal(got.out)
	}
	local := s.tree("local")
	if local["a.txt"] != "remote" || local["b"] != "equal" || len(local) != 3 {
		t.Fatalf("%q", local)
	}
	for name, content := range local {
		if strings.HasPrefix(name, "a (conflict ") && (content != "local" || !strings.HasSuffix(name, ").txt")) {
			t.Fatalf("%q: %q", name, content)
		}
	}
	s.both(local)
}

func TestSyncFirstRunMerges(t *testing.T) {
	s := setupSync(t, nil)
	s.write("local/equal", "same")
	s.write("local/differs", "aaaa")
	s.f.put("remote/equal", "same")
	s.f.put("remote/differs", "bbbb")
	s.sync()
	local := s.tree("local")
	if len(local) != 3 || local["equal"] != "same" || local["differs"] != "bbbb" {
		t.Fatalf("%q", local)
	}
	s.both(local)
}

func TestSyncRenames(t *testing.T) {
	s := setupSync(t, map[string]string{"l": "l", "r": "r", "dir/one": "1", "dir/two": "2", "rdir/x": "x"})
	ids := map[string]crypto.ID{"l2": s.f.find("remote/l").ID, "r2": s.f.find("remote/r").ID, "new/one": s.f.find("remote/dir/one").ID}
	for from, to := range map[string]string{"l": "l2", "dir": "new"} {
		if err := os.Rename(s.path("local/"+from), s.path("local/"+to)); err != nil {
			t.Fatal(err)
		}
	}
	s.f.move("remote/r", "remote/r2")
	s.f.move("remote/rdir", "remote/rnew")
	s.f.puts = 0
	s.sync()
	s.both(map[string]string{"l2": "l", "r2": "r", "new/": "", "new/one": "1", "new/two": "2", "rnew/": "", "rnew/x": "x"})
	for path, id := range ids {
		if s.f.find("remote/"+path).ID != id {
			t.Fatalf("%s lost its identity", path)
		}
	}
	if s.f.puts != 0 || len(s.localTrash()) != 0 {
		t.Fatal("a rename transferred data")
	}
}

func TestSyncRenameWithChangeOnOtherSide(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "1", "b": "1"})
	if err := os.Rename(s.path("local/a"), s.path("local/a2")); err != nil {
		t.Fatal(err)
	}
	s.f.put("remote/a", "remote change")
	s.f.move("remote/b", "remote/b2")
	s.modify("b", "local change")
	s.sync()
	s.both(map[string]string{"a2": "remote change", "b": "local change", "b2": "1"})
}

func TestSyncMassDeletionGuard(t *testing.T) {
	files := map[string]string{}
	for _, name := range strings.Split("abcdefgh", "") {
		files[name] = name
	}
	s := setupSync(t, files)
	for name := range files {
		s.remove(name)
	}
	if got := s.expect(ExitConflict, s.args()...); !strings.Contains(got.errOut, "not mounted") {
		t.Fatal(got.errOut)
	}
	s.write("local/a", "a")
	s.expect(ExitConflict, s.args()...)
	s.expect(ExitConflict, s.args("--dry-run")...)
	if got := s.remoteTree(); len(got) != len(files) {
		t.Fatalf("%q", got)
	}
	s.sync("--allow-mass-delete")
	s.both(map[string]string{"a": "a"})

	s = setupSync(t, files)
	s.f.nodes = map[crypto.ID]*api.Node{s.f.find("remote").ID: s.f.find("remote")}
	s.expect(ExitConflict, s.args()...)
	wantTree(t, "local", s.tree("local"), files)
}

func TestSyncDryRun(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "1", "b": "1", "c": "1"})
	s.modify("a", "local")
	s.f.put("remote/b", "remote")
	s.remove("c")
	s.write("local/new/x", "x")
	local, before := s.tree("local"), s.remoteTree()
	s.f.requests = nil
	got := s.sync("--dry-run")
	for _, want := range []string{"would upload changed a", "would download changed b", "would move remote file to trash c", "would create remote folder new", "would upload new/x"} {
		if !strings.Contains(got.out, want) {
			t.Errorf("%q is missing in %s", want, got.out)
		}
	}
	for _, r := range s.f.requests {
		if !strings.HasPrefix(r, "GET ") {
			t.Fatalf("dry run sent %s", r)
		}
	}
	wantTree(t, "local", s.tree("local"), local)
	wantTree(t, "remote", s.remoteTree(), before)
	s.sync()
	s.both(map[string]string{"a": "local", "b": "remote", "new/": "", "new/x": "x"})
}

func TestSyncSkipsWhatItCannotRepresent(t *testing.T) {
	s := setupSync(t, map[string]string{"d/a": "a", "d/b": "b", "x": "x", "y": "y"})
	s.write("outside", "secret")
	s.remove("x")
	if err := os.Symlink(s.path("outside"), s.path("local/x")); err != nil {
		t.Fatal(err)
	}
	remote := s.f.find("remote")
	s.f.newNode(remote, "folder", crypto.NewFolderMetadata("../up"))
	damaged := s.f.find("remote/d/a")
	damaged.MetaEnvelope[20] ^= 1
	duplicate := s.f.newNode(remote, "file", crypto.NewFileMetadata("y", "", 1, 1, ""))
	s.f.setContent(duplicate, []byte("other y"))
	got := s.sync()
	for _, want := range []string{"symbolic link", "cannot be decrypted", "shares its name", "not safe"} {
		if !strings.Contains(got.errOut, want) {
			t.Errorf("%q is missing in %s", want, got.errOut)
		}
	}
	if !strings.HasPrefix(got.out, "0 change(s)") {
		t.Fatal(got.out)
	}
	wantTree(t, "local", s.tree("local"), map[string]string{"d/": "", "d/a": "a", "d/b": "b", "y": "y"})
	damaged.MetaEnvelope[20] ^= 1
	delete(s.f.nodes, duplicate.ID)
	if n := s.f.find("remote/x"); n == nil {
		t.Fatal("the file behind the symbolic link was deleted remotely")
	}
}

func TestSyncKindMismatch(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "a", "b": "b", "c": "c"})
	s.remove("a")
	s.write("local/a/inner", "inner")
	if got := s.sync(); !strings.Contains(got.errOut, "file on one side and a folder on the other") {
		t.Fatal(got.errOut)
	}
	if s.f.tree()["remote/a"] != "a" || s.read("local/a/inner") != "inner" {
		t.Fatal("something was lost")
	}
}

func TestSyncInterruptedAndResumed(t *testing.T) {
	s := setupSync(t, map[string]string{"old": "old", "gone": "gone", "z": "z"})
	s.write("local/big", pattern(3*chunk))
	s.f.put("remote/in", "in")
	s.remove("gone")
	interruptUpload(s.env, s.f, "2", s.args()...)
	s.f.puts = 0
	s.sync()
	if s.f.puts != 1 {
		t.Fatalf("resuming sent %d chunks", s.f.puts)
	}
	s.both(map[string]string{"old": "old", "z": "z", "big": pattern(3 * chunk), "in": "in"})
}

func TestSyncWithLostState(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "a", "d/b": "b", "e": "e"})
	states, _ := filepath.Glob(filepath.Join(s.config, "sync", "*.json"))
	if len(states) != 1 {
		t.Fatalf("state files %v", states)
	}
	if err := os.Remove(states[0]); err != nil {
		t.Fatal(err)
	}
	s.f.puts = 0
	s.remove("a")
	s.sync()
	s.both(map[string]string{"a": "a", "d/": "", "d/b": "b", "e": "e"})
	if s.f.puts != 0 {
		t.Fatal("equal files were uploaded again")
	}
}

func TestSyncFileChangingWhileRead(t *testing.T) {
	s := setupSync(t, map[string]string{"keep": "k"})
	path := s.write("local/log", "first")
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == "PUT" {
			if err := os.WriteFile(path, []byte("first and second"), 0o644); err != nil {
				t.Error(err)
			}
		}
		return false
	}
	s.expect(ExitFailure, s.args()...)
	wantTree(t, "remote", s.remoteTree(), map[string]string{"keep": "k"})
	s.f.before = nil
	s.sync()
	s.both(map[string]string{"keep": "k", "log": "first and second"})
}

func TestSyncLocalChangeDuringDownload(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "1", "b": "1"})
	s.f.put("remote/a", "remote")
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(r.URL.Path, "/chunks/") {
			s.modify("a", "edited meanwhile")
		}
		return false
	}
	s.expect(ExitFailure, s.args()...)
	if s.read("local/a") != "edited meanwhile" {
		t.Fatal("a local change was overwritten")
	}
	s.f.before = nil
	if got := s.sync(); !strings.Contains(got.out, "1 conflict(s)") {
		t.Fatal(got.out)
	}
}

func TestSyncTamperedDownload(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "1", "b": "1"})
	n := s.f.put("remote/a", "remote")
	records := s.f.contents[n.Content.ID]
	records[0][15] ^= 1
	s.expect(ExitFailure, s.args()...)
	if s.read("local/a") != "1" || len(s.localTrash()) != 0 {
		t.Fatal("the local file was touched by unverified data")
	}
	records[0][15] ^= 1
	s.sync()
	s.both(map[string]string{"a": "remote", "b": "1"})
}

func TestSyncLockAndStatePrivacy(t *testing.T) {
	s := setupSync(t, map[string]string{"unique-name": "unique-content"})
	locks, _ := filepath.Glob(filepath.Join(s.config, "sync", "*.lock"))
	dir := must(store.Open(s.config))
	lock := must(dir.Lock("sync/" + filepath.Base(locks[0])))
	if got := s.expect(ExitFailure, s.args()...); !strings.Contains(got.errOut, "another sync") {
		t.Fatal(got.errOut)
	}
	lock.Close()
	s.sync()
	states, _ := filepath.Glob(filepath.Join(s.config, "sync", "*.json"))
	state := string(must(os.ReadFile(states[0])))
	n := s.f.find("remote/unique-name")
	key := s.f.nodeKey(*n)
	for _, secret := range []string{"unique-content", crypto.EncodeBase64(key[:]), s.f.token} {
		if strings.Contains(state, secret) {
			t.Fatalf("the state file contains %q", secret)
		}
	}
}

func TestSyncStopsWhenAccessIsRevoked(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "1"})
	s.write("local/b", "2")
	s.write("local/c", "3")
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		s.f.disabled = r.Method == "PUT"
		return false
	}
	s.expect(ExitAccess, s.args()...)
	s.f.before, s.f.disabled = nil, false
	s.sync()
	s.both(map[string]string{"a": "1", "b": "2", "c": "3"})
}

func TestSyncRootAndCancel(t *testing.T) {
	e, f := setup(t)
	f.put("a", "a")
	local := mkdirLocal(e, "local")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := e.runContext(ctx, strings.NewReader(""), "sync", local, "/"); got.code != ExitInterrupted {
		t.Fatalf("exit code %d", got.code)
	}
	e.ok("sync", local, "/")
	wantTree(t, "local", e.tree("local"), map[string]string{"a": "a"})
	e.expect(ExitFailure, "sync", e.path("missing"), "/")
	e.expect(ExitUsage, "sync", local, "/a")
}

func TestSyncReportsFileSizeLimit(t *testing.T) {
	s := setupSync(t, nil)
	s.write("local/a", "a")
	s.f.failTimes(1, "POST", "/uploads", 413, "too_large", nil)
	s.expect(ExitQuota, s.args()...)
}

func TestSyncSurvivesForgedRename(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "1", "b": "1"})
	if err := os.Rename(s.path("local/a"), s.path("local/c")); err != nil {
		t.Fatal(err)
	}
	forged := *s.f.put("remote/a", "remote changed")
	forged.MetaEnvelope = []byte("x")
	s.f.before = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != "PATCH" {
			return false
		}
		json.NewEncoder(w).Encode(forged)
		return true
	}
	got := s.expect(ExitFailure, s.args()...)
	if !strings.Contains(got.errOut, "different item") {
		t.Fatalf("stderr = %q", got.errOut)
	}
}
