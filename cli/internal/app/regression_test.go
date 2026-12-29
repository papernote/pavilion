package app

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

func (s *syncEnv) copyLocal(from, to string) {
	s.t.Helper()
	if err := os.RemoveAll(s.path(to)); err != nil {
		s.t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-a", s.path(from), s.path(to)).CombinedOutput(); err != nil {
		s.t.Skipf("cp -a: %s", out)
	}
}

func hasContent(tree map[string]string, content string) bool {
	for _, c := range tree {
		if c == content {
			return true
		}
	}
	return false
}

func TestSyncCopiedFolderKeepsDeletionsSafe(t *testing.T) {
	want := map[string]string{"a": "a", "b": "b", "c": "c"}
	s := setupSync(t, want)
	s.copyLocal("local", "backup")
	s.copyLocal("backup", "local")
	s.f.puts = 0
	s.sync()
	if s.f.puts != 0 {
		t.Fatal("equal files with new inodes were uploaded")
	}
	s.both(want)
}

func TestSyncSwappedFilesWithEqualTimes(t *testing.T) {
	s := setupSync(t, map[string]string{"k": "k"})
	at := time.Unix(1600000000, 0)
	for _, n := range []string{"a", "b"} {
		if err := os.Chtimes(s.write("local/"+n, "content-"+n), at, at); err != nil {
			t.Fatal(err)
		}
	}
	s.sync()
	for _, move := range [][2]string{{"a", "t"}, {"b", "a"}, {"t", "b"}} {
		if err := os.Rename(s.path("local/"+move[0]), s.path("local/"+move[1])); err != nil {
			t.Fatal(err)
		}
	}
	s.sync()
	s.both(map[string]string{"k": "k", "a": "content-b", "b": "content-a"})
}

func TestSyncMovedOlderFileOverNewer(t *testing.T) {
	s := setupSync(t, map[string]string{"k": "k", "k2": "k", "k3": "k"})
	older := time.Unix(1600000000, 0)
	if err := os.Chtimes(s.write("local/old", "older"), older, older); err != nil {
		t.Fatal(err)
	}
	s.write("local/new", "newer")
	s.sync()
	if err := os.Rename(s.path("local/old"), s.path("local/new")); err != nil {
		t.Fatal(err)
	}
	s.sync()
	s.both(map[string]string{"k": "k", "k2": "k", "k3": "k", "new": "older"})
}

func TestSyncFolderReplacedByFile(t *testing.T) {
	s := setupSync(t, map[string]string{"d/x": "x", "a": "a", "b": "b", "c": "c"})
	s.f.trash("remote/d")
	s.f.put("remote/n", "new")
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(r.URL.Path, "/chunks/") {
			s.remove("d")
			s.write("local/d", "precious user file")
		}
		return false
	}
	s.expect(ExitFailure, s.args()...)
	if s.read("local/d") != "precious user file" {
		t.Fatal("the file was changed")
	}
	s.f.before = nil
	s.sync()
	s.both(map[string]string{"a": "a", "b": "b", "c": "c", "n": "new", "d": "precious user file"})
}

func TestSyncKeepsPermissionsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	s := setupSync(t, map[string]string{"k": "k", "k2": "k"})
	secret := s.write("local/secret", "mine")
	private := func(path string) {
		t.Helper()
		if mode := must(os.Stat(path)).Mode().Perm(); mode != 0o600 {
			t.Fatalf("%s has mode %o", path, mode)
		}
	}
	if err := os.Chmod(secret, 0o600); err != nil {
		t.Fatal(err)
	}
	s.f.put("remote/secret", "other")
	s.sync()
	private(secret)
	s.f.put("remote/secret", strings.Repeat("x", 2*crypto.MinChunkSize))
	seen := 0
	s.f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		files, _ := filepath.Glob(s.path("local/.pavilion-*.tmp"))
		for _, f := range files {
			private(f)
			seen++
		}
		return false
	}
	s.sync()
	private(secret)
	if seen == 0 {
		t.Fatal("no temporary file was seen")
	}
}

func TestSyncNestedUnmount(t *testing.T) {
	files := map[string]string{"docs/": "", "photos/": ""}
	for _, c := range strings.Split("abcdefghij", "") {
		files["docs/"+c] = c
	}
	for _, c := range []string{"x", "y", "z"} {
		files["photos/"+c] = c
	}
	s := setupSync(t, nil)
	for name, content := range files {
		if content != "" {
			s.write("local/"+name, content)
		}
	}
	s.sync()
	s.remove("photos")
	mkdirLocal(s.env, "local/photos")
	if got := s.expect(ExitConflict, s.args()...); !strings.Contains(got.errOut, "photos is empty") {
		t.Fatal(got.errOut)
	}
	older := time.Unix(1600000000, 0)
	if err := os.Chtimes(s.write("local/docs/a", "older"), older, older); err != nil {
		t.Fatal(err)
	}
	s.expect(ExitConflict, s.args()...)
	wantTree(t, "remote", s.remoteTree(), files)
	wantTree(t, "local photos", s.tree("local/photos"), map[string]string{})
	s.expect(ExitConflict, s.args("--allow-empty", "docs")...)
	s.sync("--allow-empty", "photos/")
	for _, c := range []string{"x", "y", "z"} {
		delete(files, "photos/"+c)
	}
	files["docs/a"] = "older"
	s.both(files)
}

func TestSyncNeverTouchesTheConfiguration(t *testing.T) {
	e, f := setup(t)
	if err := os.Remove(e.path("ca.pem")); err != nil {
		t.Fatal(err)
	}
	e.write("doc", "doc")
	if got := e.ok("sync", e.home, "/"); !strings.Contains(got.errOut, "holds the pavilion configuration") {
		t.Fatal(got.errOut)
	}
	want := map[string]string{"doc": "doc", "config/": ""}
	wantTree(t, "remote", f.tree(), want)
	e.expect(ExitFailure, "sync", filepath.Join(e.config, "uploads"), "/")
	e.expect(ExitFailure, "upload", filepath.Join(e.config, "credentials.json"), "/")
	e.expect(ExitFailure, "upload", "-r", e.path("config"), "/")
	wantTree(t, "remote", f.tree(), want)
}

func TestUploadDuplicateSources(t *testing.T) {
	e, f := setup(t)
	a, b := e.write("a/x", "1"), e.write("b/x", "2")
	e.expect(ExitUsage, "upload", a, b, "/")
	if len(f.nodes) != 0 {
		t.Fatal("something was uploaded")
	}
}

func TestUploadDoesNotJoinDifferentFiles(t *testing.T) {
	e, f := setup(t)
	at := time.Unix(1600000000, 0)
	for name, replace := range map[string]func(path, content string) error{
		"new file": func(path, content string) error {
			if err := os.WriteFile(path+".new", []byte(content), 0o644); err != nil {
				return err
			}
			return os.Rename(path+".new", path)
		},
		"same inode": func(path, content string) error { return os.WriteFile(path, []byte(content), 0o644) },
	} {
		f.nodes = map[crypto.ID]*api.Node{}
		path := e.write("big", strings.Repeat("A", 2*chunk))
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		interruptUpload(e, f, "1", "upload", path, "/")
		want := strings.Repeat("B", 2*chunk)
		if err := replace(path, want); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		e.ok("upload", path, "/")
		if f.tree()["big"] != want {
			t.Fatalf("%s: two files were joined", name)
		}
	}
}

func TestDatesBefore1970(t *testing.T) {
	e, f := setup(t)
	path := e.write("old", "x")
	at := time.Date(1965, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Skip(err)
	}
	e.ok("upload", path, "/")
	n := f.find("old")
	if m := must(crypto.OpenMetadata(f.nodeKey(*n), n.ID, n.MetaEnvelope)); *m.Modified != at.UnixMilli() {
		t.Fatalf("modified %d", *m.Modified)
	}
	e.ok("download", "/old", e.path("copy"))
	if got := must(os.Stat(e.path("copy"))).ModTime(); !got.Equal(at) {
		t.Fatalf("got %s", got)
	}
}

func TestLogoutRemovesPrivateFiles(t *testing.T) {
	s := setupSync(t, map[string]string{"a": "a"})
	if err := os.WriteFile(filepath.Join(s.config, ".tmp-123"), []byte("credentials copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.ok("logout")
	filepath.WalkDir(s.config, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if !d.IsDir() && !strings.HasSuffix(path, ".lock") {
			t.Errorf("%s was left", path)
		}
		return nil
	})
}

func TestParentCycleIsRejected(t *testing.T) {
	e, f := setup(t)
	a := f.mkdir("a")
	b := f.mkdir("a/b")
	loop := func(n api.Node, parent crypto.ID) *api.Node { n.ParentID = &parent; return &n }
	f.before = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.RawQuery != "view=all" {
			return false
		}
		w.Write(must(jsonNodes(loop(*a, b.ID), loop(*b, a.ID))))
		return true
	}
	id := "id:" + a.ID.String()
	for _, args := range [][]string{{"sync", mkdirLocal(e, "local"), id}, {"download", "-r", id, e.path("out")}} {
		if got := e.expect(ExitFailure, args...); !strings.Contains(got.errOut, "inconsistent") {
			t.Fatal(got.errOut)
		}
	}
}

func TestDownloadCaseCollisions(t *testing.T) {
	e, f := setup(t)
	f.mkdir("dir")
	f.put("dir/Readme", "1")
	f.put("dir/README", "2")
	f.put("dir/other", "3")
	e.foldCase = true
	e.expect(ExitFailure, "download", "-r", "--overwrite", "/dir", e.path("out"))
	wantTree(t, "local", e.tree("out"), map[string]string{"other": "3"})
	e.foldCase = false
	e.ok("download", "-r", "--overwrite", "/dir", e.path("out"))
}

func TestServerLimits(t *testing.T) {
	e, f := setup(t)
	path := e.write("a", "a")
	f.failTimes(10, "PUT", "/chunks/", 429, "rate_limited", http.Header{"Retry-After": {"1"}})
	e.ok("upload", path, "/")
	f.failTimes(1, "GET", "/chunks/", 410, "gone", nil)
	if got := e.expect(ExitNotFound, "download", "/a", e.path("b")); !strings.Contains(got.errOut, "removed on the server") {
		t.Fatal(got.errOut)
	}
	// An upload that vanished on the server starts again with a new ID.
	f.failTimes(1, "PUT", "/chunks/", 410, "gone", nil)
	e.ok("upload", e.write("c", "c"), "/")
	wantTree(t, "remote", f.tree(), map[string]string{"a": "a", "c": "c"})
}

// TestSyncPowerLoss needs root and PAVILION_TEST_IMAGE, the path of a small ext4 image that it may overwrite.
func TestSyncPowerLoss(t *testing.T) {
	img := os.Getenv("PAVILION_TEST_IMAGE")
	if img == "" {
		t.Skip("PAVILION_TEST_IMAGE is not set")
	}
	run := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %s", name, args, out)
		}
	}
	mnt := t.TempDir()
	run("mount", "-o", "loop", img, mnt)
	t.Cleanup(func() { exec.Command("umount", mnt).Run() })
	local := filepath.Join(mnt, crypto.NewID().String())
	if err := os.Mkdir(local, 0o755); err != nil {
		t.Fatal(err)
	}
	e, f := setup(t)
	f.mkdir("remote")
	for _, n := range []string{"doc", "k1", "k2", "k3", "k4"} {
		if err := os.WriteFile(filepath.Join(local, n), []byte("v1 "+n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.ok("sync", local, "/remote")
	run("sync")
	f.put("remote/doc", "v2 written on another computer")
	f.mkdir("remote/dir")
	f.put("remote/dir/new", "new")
	e.ok("sync", local, "/remote")
	want := f.tree()
	run("cp", img, img+".crash")
	run("umount", mnt)
	run("mount", "-o", "loop", img+".crash", mnt)
	if got := string(must(os.ReadFile(filepath.Join(local, "doc")))); got != "v2 written on another computer" {
		t.Errorf("after the crash the file holds %q", got)
	}
	if got := e.ok("sync", local, "/remote"); !strings.HasPrefix(got.out, "0 change(s)") {
		t.Errorf("the sync after the crash was not idle: %s", got.out)
	}
	wantTree(t, "remote", f.tree(), want)
}

func jsonNodes(nodes ...*api.Node) ([]byte, error) {
	return json.Marshal(map[string][]*api.Node{"nodes": nodes})
}
