package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pavilion/cli/internal/crypto"
)

func hasName(m map[string]string, name string) bool {
	_, ok := m[name]
	return ok
}

// remoteTrash maps the names of trashed files to their content; equal names get a prefix.
func (s *syncEnv) remoteTrash() map[string]string {
	s.t.Helper()
	out := map[string]string{}
	for _, n := range s.f.nodes {
		if n.TrashedAt == nil || n.Kind != "file" {
			continue
		}
		// Restoring for a moment also checks that the copy can be decrypted on its own.
		at := n.TrashedAt
		n.TrashedAt = nil
		for path, m := range s.f.paths() {
			if m == n {
				name := s.f.name(*n)
				for hasName(out, name) {
					name = "again " + name
				}
				out[name] = s.f.tree()[path]
			}
		}
		n.TrashedAt = at
	}
	return out
}

func (s *syncEnv) putAt(path, content string, at time.Time) {
	n := s.f.put(path, content)
	key := s.f.nodeKey(*n)
	m := must(crypto.OpenMetadata(key, n.ID, n.MetaEnvelope))
	m.Modified = new(at.UnixMilli())
	n.MetaEnvelope = must(crypto.SealMetadata(key, n.ID, m))
	n.Revision++
}

func (s *syncEnv) setTime(name string, at time.Time) {
	s.t.Helper()
	if err := os.Chtimes(s.path("local/"+name), at, at); err != nil {
		s.t.Fatal(err)
	}
}

func TestSyncKeepsReplacedVersion(t *testing.T) {
	s := setupSync(t, map[string]string{"dir/doc.txt": "v1", "k": "k"})
	id := s.f.find("remote/dir/doc.txt").ID
	s.modify("dir/doc.txt", "v2")
	s.sync()
	trash := s.remoteTrash()
	if len(trash) != 1 {
		t.Fatalf("%q", trash)
	}
	for name, content := range trash {
		if content != "v1" || !strings.HasPrefix(name, "doc (replaced 20") || !strings.HasSuffix(name, ").txt") {
			t.Fatalf("%q", trash)
		}
	}
	s.both(map[string]string{"dir/": "", "dir/doc.txt": "v2", "k": "k"})
	if s.f.find("remote/dir/doc.txt").ID != id {
		t.Fatal("the node was replaced")
	}
	s.modify("dir/doc.txt", "version 3")
	s.sync("--discard-replaced")
	if len(s.remoteTrash()) != 1 {
		t.Fatal("--discard-replaced kept a version")
	}
}

func TestSyncRollbackKeepsNewerRemote(t *testing.T) {
	for name, c := range map[string]struct {
		remote  time.Time
		restore func(s *syncEnv)
		notice  bool
	}{
		"preserved dates":  {time.Now(), func(s *syncEnv) { s.copyLocal("backup", "local") }, true},
		"new dates":        {time.Now(), func(s *syncEnv) { s.modify("doc", "v1") }, false},
		"remote was older": {time.Now().Add(-time.Hour), func(s *syncEnv) { s.copyLocal("backup", "local") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := setupSync(t, map[string]string{"doc": "v1", "k1": "k", "k2": "k"})
			s.setTime("doc", time.Now().Add(-time.Minute))
			s.sync()
			s.copyLocal("local", "backup")
			s.putAt("remote/doc", "v2 newer remote", c.remote)
			s.sync()
			c.restore(s)
			got := s.sync()
			if strings.Contains(got.errOut, "older than at the last sync") != c.notice {
				t.Errorf("notice: %q", got.errOut)
			}
			if !strings.HasPrefix(got.out, "upload changed doc") || !hasContent(s.remoteTrash(), "v2 newer remote") {
				t.Errorf("%s, trash %q", got.out, s.remoteTrash())
			}
			s.both(map[string]string{"doc": "v1", "k1": "k", "k2": "k"})
		})
	}
}

func TestSyncUploadsEditsWhateverTheirDate(t *testing.T) {
	s := setupSync(t, map[string]string{"del": "d", "k": "k", "k2": "k"})
	s.putAt("remote/doc", "from a fast clock", time.Now().Add(time.Hour))
	s.sync()
	s.write("local/doc", "edit one")
	s.sync()
	s.both(map[string]string{"doc": "edit one", "del": "d", "k": "k", "k2": "k"})
	info := must(os.Stat(s.path("local/doc")))
	s.write("local/doc", "edit two with the old date")
	s.setTime("doc", info.ModTime())
	s.remove("del")
	s.sync()
	s.both(map[string]string{"doc": "edit two with the old date", "k": "k", "k2": "k"})
}

// Every request of a replacement is hit by a crash, before and after it took effect.
func TestSyncReplacementCrash(t *testing.T) {
	for _, step := range []string{"/copy", "/trash", "/commit"} {
		for _, effective := range []bool{false, true} {
			for _, change := range []string{"none", "local", "remote"} {
				t.Run(strings.Join([]string{step[1:], map[bool]string{false: "before", true: "after"}[effective], change}, " "), func(t *testing.T) {
					s := setupSync(t, map[string]string{"doc": "v1", "k1": "k", "k2": "k"})
					s.modify("doc", "v2 local")
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					crash := func(r *http.Request) bool {
						if ctx.Err() != nil || r.Method != "POST" || !strings.HasSuffix(r.URL.Path, step) {
							return false
						}
						// The state that a killed process leaves is the one on disk now.
						s.copyLocal("config", "crashed")
						cancel()
						return true
					}
					if effective {
						s.f.after = crash
					} else {
						s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
							if crash(r) {
								stopClient(cancel)
							}
							return false
						}
					}
					if got := s.runContext(ctx, strings.NewReader(""), s.args()...); got.code != ExitInterrupted {
						t.Fatalf("exit code %d: %s", got.code, got.errOut)
					}
					s.f.before, s.f.after = nil, nil
					s.copyLocal("crashed", "config")
					want := "v2 local"
					switch change {
					case "local":
						want = "v3 local, longer"
						s.modify("doc", want)
					case "remote":
						s.f.put("remote/doc", "v3 remote")
					}
					s.sync()
					local := s.tree("local")
					for name := range local {
						if strings.Contains(name, "replaced") {
							t.Fatalf("the leftover copy was synchronized: %q", local)
						}
					}
					versions := s.remoteTrash()
					for name, content := range local {
						versions["live "+name] = content
					}
					if !hasContent(versions, want) {
						t.Errorf("%q is lost: %q", want, versions)
					}
					if change == "remote" {
						if local["doc"] != "v3 remote" {
							t.Errorf("%q", local)
						}
					} else if !hasContent(s.remoteTrash(), "v1") {
						t.Errorf("v1 is lost: %q", versions)
					}
					copies := 0
					for name := range s.remoteTrash() {
						if strings.Contains(name, "replaced") {
							copies++
						}
					}
					// The interrupted attempt and the repeated one may each leave a copy; both share their content.
					if copies > 2 {
						t.Errorf("%d copies are in the trash", copies)
					}
					s.both(local)
				})
			}
		}
	}
}

// A proxy that answers for the server must not make the client believe that the copy is in the trash.
func TestSyncUnconfirmedTrashIsAFailure(t *testing.T) {
	s := setupSync(t, map[string]string{"doc": "v1", "k": "k", "k2": "k"})
	s.modify("doc", "v2 local")
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/trash") }
	s.expect(ExitFailure, s.args()...)
	s.f.before = nil
	s.replacedPath()
	s.sync()
	if !hasContent(s.remoteTrash(), "v1") {
		t.Fatalf("the leftover is not in the trash: %q", s.f.tree())
	}
	s.both(map[string]string{"doc": "v2 local", "k": "k", "k2": "k"})
}

func TestSyncPlansAgainAfterRemoteChange(t *testing.T) {
	for _, step := range []string{"/copy", "/commit"} {
		s := setupSync(t, map[string]string{"doc": "v1", "k": "k", "k2": "k"})
		s.modify("doc", "v2 local")
		done := false
		s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
			if !done && strings.HasSuffix(r.URL.Path, step) {
				done = true
				s.f.setContent(s.f.find("remote/doc"), []byte("v2 remote"))
			}
			return false
		}
		if got := s.sync(); !strings.Contains(got.out, "1 conflict(s)") {
			t.Fatalf("%s: %s%s", step, got.out, got.errOut)
		}
		local := s.tree("local")
		if local["doc"] != "v2 remote" || !hasContent(local, "v2 local") || len(local) != 4 {
			t.Fatalf("%s: %q", step, local)
		}
		s.both(local)
	}
}

func TestSyncGivesUpOnConstantRemoteChanges(t *testing.T) {
	s := setupSync(t, map[string]string{"doc": "v1", "k": "k", "k2": "k"})
	s.modify("doc", "v2 local")
	copies := 0
	s.f.before = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/copy") {
			return false
		}
		copies++
		writeFakeError(w, fakeError{409, "conflict"})
		return true
	}
	s.expect(ExitFailure, s.args()...)
	if copies != 3 {
		t.Fatalf("%d attempts", copies)
	}
}

func TestSyncLeftoverCopyThatWasEdited(t *testing.T) {
	s := setupSync(t, map[string]string{"doc": "v1", "k": "k", "k2": "k"})
	s.modify("doc", "v2 local")
	s.f.failTimes(1, "POST", "/trash", 403, "forbidden", nil)
	s.expect(ExitAccess, s.args()...)
	for path := range s.f.paths() {
		if strings.Contains(path, "replaced") {
			s.f.move(path, "remote/mine")
		}
	}
	s.sync()
	s.both(map[string]string{"doc": "v2 local", "mine": "v1", "k": "k", "k2": "k"})
}

func TestSyncChecksScopesFirst(t *testing.T) {
	for _, missing := range []string{"files:write", "files:delete"} {
		s := setupSync(t, map[string]string{"doc": "v1"})
		s.modify("doc", "v2")
		s.f.scopes = nil
		for _, scope := range allScopes {
			if scope != missing {
				s.f.scopes = append(s.f.scopes, scope)
			}
		}
		s.f.requests = nil
		if got := s.expect(ExitAccess, s.args()...); !strings.Contains(got.errOut, missing) {
			t.Fatal(got.errOut)
		}
		for _, r := range s.f.requests {
			if !strings.HasPrefix(r, "GET ") {
				t.Fatalf("sent %s", r)
			}
		}
	}
}

// The state is changed so that a new file seems to have the inode of a deleted one.
func TestSyncReusedInodeIsNoRename(t *testing.T) {
	for _, birth := range []string{"different", "unknown"} {
		s := setupSync(t, map[string]string{"old": "AAAA", "k": "k", "k2": "k"})
		at := time.Unix(1600000000, 0)
		s.setTime("old", at)
		s.sync()
		path := s.path("local/old")
		// Writing in place keeps the inode, so only the creation time or the content can tell.
		if err := os.Rename(path, s.path("local/new")); err != nil {
			t.Fatal(err)
		}
		s.write("local/new", "BBBB")
		s.setTime("new", at)
		s.editState(func(e map[string]any) {
			if birth == "unknown" {
				delete(e, "birth")
			} else {
				e["birth"] = 1
			}
		})
		s.sync()
		s.both(map[string]string{"new": "BBBB", "k": "k", "k2": "k"})
		if !hasContent(s.remoteTrash(), "AAAA") {
			t.Fatalf("%s: the old file is not in the trash", birth)
		}
	}
}

func (s *syncEnv) editState(edit func(entry map[string]any)) {
	s.t.Helper()
	files := must(filepath.Glob(filepath.Join(s.config, "sync", "*.json")))
	if len(files) != 1 {
		s.t.Fatalf("%d state files", len(files))
	}
	var state map[string]any
	d := json.NewDecoder(bytes.NewReader(must(os.ReadFile(files[0]))))
	d.UseNumber()
	if err := d.Decode(&state); err != nil {
		s.t.Fatal(err)
	}
	for _, e := range state["entries"].(map[string]any) {
		edit(e.(map[string]any))
	}
	if err := os.WriteFile(files[0], must(json.Marshal(state)), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *syncEnv) crashAt(step string) {
	s.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.f.after = func(r *http.Request) bool {
		if ctx.Err() != nil || r.Method != "POST" || !strings.HasSuffix(r.URL.Path, step) {
			return false
		}
		s.copyLocal("config", "crashed")
		cancel()
		return true
	}
	if got := s.runContext(ctx, strings.NewReader(""), s.args()...); got.code != ExitInterrupted {
		s.t.Fatalf("exit code %d: %s", got.code, got.errOut)
	}
	s.f.after = nil
	s.copyLocal("crashed", "config")
}

func (s *syncEnv) replacedPath() string {
	s.t.Helper()
	for path := range s.f.paths() {
		if strings.Contains(path, "(replaced ") {
			return path
		}
	}
	s.t.Fatal("there is no copy")
	return ""
}

func TestSyncCopySurvivesEmptiedTrash(t *testing.T) {
	s := setupSync(t, map[string]string{"doc": "v1", "k": "k", "k2": "k"})
	s.modify("doc", "v2 local")
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/commit") {
			for id, n := range s.f.nodes {
				if n.TrashedAt != nil {
					delete(s.f.nodes, id)
				}
			}
		}
		return false
	}
	s.sync()
	if !hasContent(s.remoteTrash(), "v1") {
		t.Fatal("v1 is lost")
	}
}

func TestSyncLeavesCopiesOfTheUser(t *testing.T) {
	for name, claim := range map[string]func(s *syncEnv, path string){
		"moved": func(s *syncEnv, path string) { s.f.move(path, "remote/keep/"+strings.TrimPrefix(path, "remote/")) },
		"restored": func(s *syncEnv, path string) {
			// The server raises the revision for trashing and for restoring.
			s.f.find(path).Revision += 2
		},
	} {
		s := setupSync(t, map[string]string{"doc": "v1", "keep/x": "x", "k": "k"})
		s.modify("doc", "v2 local")
		s.crashAt("/commit")
		claim(s, s.replacedPath())
		s.sync()
		if s.f.tree()[s.replacedPath()] != "v1" || len(s.remoteTrash()) != 0 {
			t.Fatalf("%s: %q", name, s.remoteTrash())
		}
		s.both(s.tree("local"))
	}
}

func TestSyncKeepsCopyOfDeletedOriginal(t *testing.T) {
	for _, step := range []string{"/copy", "/commit"} {
		for name, remove := range map[string]func(f *fakeServer){
			"trashed":        func(f *fakeServer) { f.trash("remote/d/doc") },
			"purged":         func(f *fakeServer) { delete(f.nodes, f.find("remote/d/doc").ID) },
			"folder trashed": func(f *fakeServer) { f.trash("remote/d") },
		} {
			t.Run(step[1:]+" "+name, func(t *testing.T) {
				s := setupSync(t, map[string]string{"d/doc": "v1", "k": "k", "k2": "k"})
				s.modify("d/doc", "v2 local")
				s.crashAt(step)
				path := s.replacedPath()
				copied := s.f.find(path)
				remove(s.f)
				s.sync("--dry-run")
				s.sync()
				if copied.TrashedAt != nil {
					t.Fatal("the copy was moved to the trash")
				}
				if name != "folder trashed" {
					rel := strings.TrimPrefix(path, "remote/")
					if s.f.tree()[path] != "v1" || s.tree("local")[rel] != "v1" {
						t.Fatalf("remote %q, local %q", s.f.tree(), s.tree("local"))
					}
				}
				s.both(s.tree("local"))
			})
		}
	}
}

func TestSyncRemovesOnlyItsOwnLeftovers(t *testing.T) {
	s := setupSync(t, map[string]string{"d/a": "a", "k": "k"})
	var state struct {
		Owner string `json:"temp_owner"`
	}
	files := must(filepath.Glob(filepath.Join(s.config, "sync", "*.json")))
	if err := json.Unmarshal(must(os.ReadFile(files[0])), &state); err != nil {
		t.Fatal(err)
	}
	id := func() string { return crypto.NewID().String() }
	own := ".pavilion-" + state.Owner + "-"
	gone := []string{own + id() + ".tmp", "d/" + own + id() + ".tmp"}
	kept := []string{".pavilion-" + id() + "-" + id() + ".tmp", own + "notes.tmp", own + id() + ".txt"}
	for _, name := range append(gone, kept...) {
		s.write("local/"+name, "x")
	}
	s.write("outside/"+own+id()+".tmp", "x")
	link := own + id() + ".tmp"
	for name, target := range map[string]string{link: s.path("local/k"), "linked": s.path("outside")} {
		if err := os.Symlink(target, s.path("local/"+name)); err != nil {
			t.Skip(err)
		}
	}
	s.sync("--dry-run")
	for _, name := range gone {
		s.read("local/" + name)
	}
	s.sync()
	for _, name := range gone {
		if _, err := os.Lstat(s.path("local/" + name)); err == nil {
			t.Errorf("%s was left", name)
		}
	}
	for _, name := range append(kept, link, "linked", "k") {
		if _, err := os.Lstat(s.path("local/" + name)); err != nil {
			t.Error(err)
		}
	}
	if len(s.tree("outside")) != 1 {
		t.Error("a file behind a symbolic link was removed")
	}
}

func TestSyncFileReplacedDuringDownload(t *testing.T) {
	s := setupSync(t, map[string]string{"doc": "v1", "k": "k", "k2": "k"})
	s.f.put("remote/doc", "v2 remote")
	done := false
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if !done && strings.Contains(r.URL.Path, "/chunks/") {
			done = true
			s.f.setContent(s.f.find("remote/doc"), []byte("v3 remote"))
		}
		return false
	}
	s.sync()
	if !done {
		t.Fatal("nothing was downloaded")
	}
	s.both(map[string]string{"doc": "v3 remote", "k": "k", "k2": "k"})
}

func TestSyncFailedCommitLeavesNoLiveCopy(t *testing.T) {
	s := setupSync(t, map[string]string{"doc": "v1", "k": "k", "k2": "k"})
	s.modify("doc", "v2 local")
	s.write("local/small", "fits")
	s.f.failTimes(1, "POST", "/commit", 413, "quota_exceeded", nil)
	got := s.expect(ExitQuota, s.args()...)
	if !strings.Contains(got.errOut, "trash also use quota") {
		t.Fatal(got.errOut)
	}
	if s.f.tree()["remote/small"] != "fits" {
		t.Fatal("the run stopped at the quota error")
	}
	for path := range s.f.paths() {
		if strings.Contains(path, "replaced") {
			t.Fatalf("%s was left", path)
		}
	}
	s.sync()
	s.both(map[string]string{"doc": "v2 local", "small": "fits", "k": "k", "k2": "k"})
}

func TestSyncAllowEmptyNeedsAFolder(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "a"})
	for _, dir := range []string{"", ".", "./", "a/..", "../x", s.path("local")} {
		s.expect(ExitUsage, s.args("--allow-empty", dir)...)
	}
}

func TestSyncGuardInLaterPass(t *testing.T) {
	s := setupSync(t, map[string]string{"doc": "v1", "a": "a", "b": "b", "c": "c", "d": "d"})
	s.modify("doc", "v2 local")
	done := false
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if !done && strings.HasSuffix(r.URL.Path, "/copy") {
			done = true
			s.f.setContent(s.f.find("remote/doc"), []byte("v2 remote"))
			now := int64(1)
			for _, name := range []string{"a", "b", "c", "d"} {
				s.f.find("remote/" + name).TrashedAt = &now
			}
		}
		return false
	}
	if got := s.expect(ExitConflict, s.args()...); !strings.Contains(got.errOut, "Earlier changes of this run") {
		t.Fatal(got.errOut)
	}
}

func TestSyncComparesInsteadOfUploading(t *testing.T) {
	s := setupSync(t, map[string]string{"photo": "pixels", "touched": "same", "mode": "mode", "renamed": "renamed"})
	at := must(os.Stat(s.path("local/photo"))).ModTime()
	s.write("local/photo", "PIXELS")
	s.setTime("photo", at)
	s.setTime("touched", time.Now().Add(time.Hour))
	if err := os.Chmod(s.path("local/mode"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(s.path("local/renamed"), s.path("local/renamed2")); err != nil {
		t.Fatal(err)
	}
	s.f.puts, s.f.requests = 0, nil
	s.sync()
	if s.f.puts != 1 || len(s.remoteTrash()) != 1 {
		t.Fatalf("%d uploads, trash %q", s.f.puts, s.remoteTrash())
	}
	renamed := s.f.find("remote/renamed2").ID.String()
	for _, r := range s.f.requests {
		if strings.HasPrefix(r, "GET ") && strings.Contains(r, renamed) && strings.Contains(r, "/chunks/") {
			t.Fatal("a renamed file was downloaded")
		}
	}
	s.f.requests = nil
	s.both(map[string]string{"photo": "PIXELS", "touched": "same", "mode": "mode", "renamed2": "renamed"})
	for _, r := range s.f.requests {
		if strings.Contains(r, "/chunks/") {
			t.Fatalf("an idle run sent %s", r)
		}
	}
}

func TestSyncOwnRenamesAndDownloadsAreNoChanges(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "a", "b": "b", "c": "c"})
	s.f.move("remote/a", "remote/a2")
	s.f.move("remote/c", "remote/c2")
	s.f.put("remote/c2", "changed too")
	s.f.put("remote/new", "new")
	s.sync()
	s.f.requests = nil
	s.both(map[string]string{"a2": "a", "b": "b", "c2": "changed too", "new": "new"})
	for _, r := range s.f.requests {
		if strings.Contains(r, "/chunks/") {
			t.Fatalf("an idle run sent %s", r)
		}
	}
}

func TestSyncWaitsForLimitsOnNodeChanges(t *testing.T) {
	s := setupSync(t, map[string]string{"x/doc": "v1", "x/old": "old"})
	want := map[string]string{"x/": "", "x/doc": "v2 local"}
	s.modify("x/doc", "v2 local")
	s.remove("x/old")
	for _, c := range strings.Split("abcdefghijklmnopqrst", "") {
		s.write("local/dir"+c+"/f", c)
		want["dir"+c+"/"], want["dir"+c+"/f"] = "", c
	}
	calls := 0
	s.f.before = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "GET" || !strings.Contains(r.URL.Path, "/nodes") {
			return false
		}
		// Each change is refused more often than other errors are retried.
		if calls++; calls%9 == 0 {
			return false
		}
		w.Header().Set("Retry-After", "2")
		writeFakeError(w, fakeError{429, "rate_limited"})
		return true
	}
	s.slept = nil
	s.sync()
	for _, d := range s.slept {
		if d < 2*time.Second {
			t.Fatalf("waited only %s", d)
		}
	}
	s.f.before = nil
	s.both(want)
}
