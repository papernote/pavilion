package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

const chunk = crypto.DefaultChunkSize

func pattern(n int) string { return strings.Repeat("0123456789abcdef!", n/17+1)[:n] }

func TestUploadDownloadRoundTrip(t *testing.T) {
	e, f := setup(t)
	want := map[string]string{"dir/": "", "dir/sub/": "", "dir/empty": "", "dir/sub/zażółć.txt": "x", "dir/exact": pattern(chunk), "dir/big": pattern(2*chunk + 3)}
	for name, content := range want {
		if !strings.HasSuffix(name, "/") {
			e.write("src/"+name, content)
		}
	}
	if err := os.Symlink(e.path("src/dir/empty"), e.path("src/dir/link")); err != nil {
		t.Fatal(err)
	}
	e.expect(ExitUsage, "upload", e.path("src/dir"), "/")
	if got := e.ok("upload", e.path("src/dir"), "/", "-r"); !strings.Contains(got.errOut, "skipped") {
		t.Fatal("the symbolic link was not mentioned")
	}
	wantTree(t, "remote", f.tree(), want)

	if err := os.Mkdir(e.path("dst"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.ok("download", "-r", "/dir", e.path("dst"))
	wantTree(t, "local", e.tree("dst"), want)
	modified := must(os.Stat(e.path("src/dir/big"))).ModTime().UnixMilli()
	if got := must(os.Stat(e.path("dst/dir/big"))).ModTime().UnixMilli(); got != modified {
		t.Fatalf("modification time %d, want %d", got, modified)
	}
	e.ok("download", "/dir/sub/zażółć.txt", e.path("renamed"))
	if e.read("renamed") != "x" {
		t.Fatal("wrong content")
	}
	e.ok("download", "-r", "/", e.path("dst2"))
	wantTree(t, "root", e.tree("dst2"), want)
}

func TestOverwriteRules(t *testing.T) {
	e, f := setup(t)
	node := f.put("a.txt", "old")
	id := node.ID
	local := e.write("a.txt", "new")
	e.expect(ExitConflict, "upload", local, "/")
	if got := e.ok("upload", "--overwrite", local, "/"); !strings.Contains(got.out, "replaced ") {
		t.Fatal(got.out)
	}
	wantTree(t, "remote", f.tree(), map[string]string{"a.txt": "new"})
	if f.find("a.txt").ID != id {
		t.Fatal("overwriting created a new node")
	}
	e.write("a.txt", "precious")
	e.expect(ExitConflict, "download", "/a.txt", local)
	if e.read("a.txt") != "precious" {
		t.Fatal("the local file was overwritten")
	}
	if err := os.Chmod(local, 0o640); err != nil {
		t.Fatal(err)
	}
	e.ok("download", "--overwrite", "/a.txt", local)
	if e.read("a.txt") != "new" {
		t.Fatal("the local file was not replaced")
	}
	if mode := must(os.Stat(local)).Mode().Perm(); runtime.GOOS != "windows" && mode != 0o640 {
		t.Fatalf("mode %o", mode)
	}
}

func TestDownloadOverwriteKeepsNewerEdits(t *testing.T) {
	for name, edit := range map[string]func(e *env, path string) error{
		"in place": func(e *env, _ string) error { e.write("a.txt", "newer"); return nil },
		"saved by rename": func(e *env, path string) error {
			return os.Rename(e.write("a.new", "newer"), path)
		},
	} {
		e, f := setup(t)
		f.put("a.txt", "remote")
		local := e.write("a.txt", "local")
		f.before = func(_ http.ResponseWriter, r *http.Request) bool {
			if strings.Contains(r.URL.Path, "/chunks/") {
				if err := edit(e, local); err != nil {
					t.Error(err)
				}
			}
			return false
		}
		if got := e.expect(ExitConflict, "download", "--overwrite", "/a.txt", local); !strings.Contains(got.errOut, "was kept") {
			t.Fatal(got.errOut)
		}
		if got := e.read("a.txt"); got != "newer" {
			t.Fatalf("%s: %q", name, got)
		}
	}
}

func TestDownloadIsVerifiedBeforePublishing(t *testing.T) {
	e, f := setup(t)
	content := pattern(3 * crypto.MinChunkSize)
	n := f.put("a", content)
	records := f.contents[n.Content.ID]
	original := slices.Clone(records)
	tamper := map[string]func(){
		"flipped":   func() { records[1] = bytes.Clone(records[1]); records[1][20] ^= 1 },
		"swapped":   func() { records[0], records[1] = records[1], records[0] },
		"truncated": func() { records[2] = records[2][:100] },
		"longer":    func() { records[2] = append(bytes.Clone(records[2]), 0) },
	}
	// The server may still answer a request that the last download gave up.
	change := func(edit func()) {
		f.mu.Lock()
		defer f.mu.Unlock()
		copy(records, original)
		edit()
	}
	for name, apply := range tamper {
		change(apply)
		if got := e.run("download", "/a", e.path("out")); got.code == ExitOK {
			t.Fatalf("%s: accepted", name)
		}
	}
	change(func() { n.Content.ChunkCount-- })
	e.expect(ExitIntegrity, "download", "/a", e.path("out"))
	change(func() { n.Content.ChunkCount++ })
	if files, _ := filepath.Glob(e.path(".pavilion-*")); len(files) != 0 {
		t.Fatalf("temporary files were left: %v", files)
	}
	if _, err := os.Lstat(e.path("out")); err == nil {
		t.Fatal("an unverified file was published")
	}
	e.ok("download", "/a", e.path("out"))
	if e.read("out") != content {
		t.Fatal("wrong content")
	}
}

func TestDownloadUnsafeNames(t *testing.T) {
	e, f := setup(t)
	f.mkdir("dir")
	dir := f.find("dir")
	for _, name := range []string{"..", ".", "../evil", "a\\b", "nul\x00", "CON", "lpt1.txt", "aux.tar.gz", "tab\t", "good"} {
		n := f.newNode(dir, "file", crypto.NewFileMetadata(name, "", 1, 1, ""))
		f.setContent(n, []byte("x"))
	}
	folder := f.newNode(dir, "folder", crypto.NewFolderMetadata(".."))
	f.setContent(f.newNode(folder, "file", crypto.NewFileMetadata("evil", "", 1, 1, "")), []byte("x"))
	e.write("dst/keep", "")
	got := e.expect(ExitFailure, "download", "-r", "/dir", e.path("dst"))
	if strings.ContainsAny(got.errOut, "\x00\t") {
		t.Fatalf("control characters were printed: %q", got.errOut)
	}
	wantTree(t, "local", e.tree("."), map[string]string{
		"ca.pem": e.read("ca.pem"), "config/": "", "config/pavilion/": "", "config/pavilion/sync/": "", "config/pavilion/uploads/": "",
		"config/pavilion/credentials.json": e.read("config/pavilion/credentials.json"), "config/pavilion/login.lock": "",
		"dst/": "", "dst/keep": "", "dst/dir/": "", "dst/dir/good": "x",
	})
}

func TestDownloadDoesNotFollowSymlinks(t *testing.T) {
	e, f := setup(t)
	f.mkdir("dir")
	f.mkdir("dir/sub")
	f.put("dir/sub/a", "remote")
	f.put("dir/b", "remote")
	e.write("outside/a", "outside")
	if err := os.MkdirAll(e.path("dst/dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"dst/dir/sub": "outside", "dst/dir/b": "outside/a"} {
		if err := os.Symlink(e.path(target), e.path(link)); err != nil {
			t.Fatal(err)
		}
	}
	e.expect(ExitFailure, "download", "-r", "--overwrite", "/dir", e.path("dst"))
	wantTree(t, "outside", e.tree("outside"), map[string]string{"a": "outside"})
}

func TestAmbiguousAndMissingPaths(t *testing.T) {
	e, f := setup(t)
	f.mkdir("Docs")
	docs := f.find("Docs")
	first := f.newNode(docs, "file", crypto.NewFileMetadata("a", "", 1, 1, ""))
	f.setContent(first, []byte("1"))
	second := f.newNode(docs, "file", crypto.NewFileMetadata("a", "", 1, 1, ""))
	f.setContent(second, []byte("2"))
	got := e.expect(ExitNotFound, "download", "/Docs/a", e.path("out"))
	if !strings.Contains(got.errOut, "id:"+first.ID.String()) || !strings.Contains(got.errOut, "id:"+second.ID.String()) {
		t.Fatal(got.errOut)
	}
	e.ok("download", "id:"+second.ID.String(), e.path("out"))
	if e.read("out") != "2" {
		t.Fatal("wrong file")
	}
	e.expect(ExitNotFound, "ls", "/Docs/missing")
	e.expect(ExitNotFound, "ls", "/Docs/a/b")
	e.expect(ExitNotFound, "ls", "id:"+crypto.NewID().String())
	e.expect(ExitFailure, "ls", "Docs")
	e.expect(ExitFailure, "ls", "/Docs/../Docs")
}

func TestListing(t *testing.T) {
	e, f := setup(t)
	f.mkdir("Folder")
	f.put("b\x1b[31m\u202e.txt", "12345")
	damaged := f.put("damaged", "x")
	damaged.MetaEnvelope[20] ^= 1
	got := e.ok("ls")
	if got.out != "Folder/\n[unreadable "+damaged.ID.String()+"]\nb\\x1b[31m\\u202e.txt\n" {
		t.Fatalf("%q", got.out)
	}
	e.ok("ls", "-l")
	got = e.ok("ls", "--json", "/")
	if strings.ContainsAny(got.out, "\x1b\u202e") {
		t.Fatalf("%q", got.out)
	}
	var items []listItem
	if err := json.Unmarshal([]byte(got.out), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[2].Name != "b\x1b[31m\u202e.txt" || *items[2].Size != 5 || items[1].Error == "" {
		t.Fatalf("%+v", items)
	}
	f.nodes = map[crypto.ID]*api.Node{}
	if got := e.ok("ls", "--json"); got.out != "[]\n" {
		t.Fatalf("%q", got.out)
	}
}

func TestMkdirRenameRemove(t *testing.T) {
	e, f := setup(t)
	e.expect(ExitNotFound, "mkdir", "/a/b")
	e.ok("mkdir", "-p", "/a/b")
	e.ok("mkdir", "-p", "/a/b")
	e.expect(ExitConflict, "mkdir", "/a/b")
	f.put("a/f", "1")
	f.put("a/g", "2")
	e.expect(ExitConflict, "rename", "/a/f", "g")
	e.ok("rename", "/a/f", "h")
	e.ok("rename", "/a/h", "/a/b/i")
	e.ok("rename", "/a/b/i", "/j")
	e.expect(ExitFailure, "rename", "/j", "x/y")
	wantTree(t, "remote", f.tree(), map[string]string{"a/": "", "a/b/": "", "a/g": "2", "j": "1"})

	f.dropAfter("PATCH", "/nodes/")
	e.ok("rename", "/j", "k")
	f.dropAfter("POST", "/trash")
	e.ok("rm", "/k")
	id := ""
	for _, n := range f.nodes {
		if n.TrashedAt != nil {
			id = "id:" + n.ID.String()
		}
	}
	e.expect(ExitUsage, "rm", "/a")
	e.expect(ExitUsage, "rm", "-r", "/")
	e.expect(ExitFailure, "rm", "--permanent", "/a/g")
	if got := e.runContext(context.Background(), strings.NewReader("no\n"), "rm", "--permanent", "/a/g"); got.code != ExitFailure {
		t.Fatal(got.code)
	}
	wantTree(t, "remote", f.tree(), map[string]string{"a/": "", "a/b/": "", "a/g": "2"})
	if got := e.runContext(context.Background(), strings.NewReader("yes\n"), "rm", "--permanent", "/a/g", id); got.code != ExitOK {
		t.Fatal(got.errOut)
	}
	if len(f.nodes) != 2 {
		t.Fatalf("%d nodes left", len(f.nodes))
	}
	e.ok("rm", "-r", "/a")
	wantTree(t, "remote", f.tree(), map[string]string{})
}

func TestChunkRetrySendsTheSameRecord(t *testing.T) {
	e, f := setup(t)
	path := e.write("a", pattern(chunk+5))
	tries, sums := 0, map[string]bool{}
	record := func(r *http.Request) {
		tries++
		sums[r.URL.Path[len(r.URL.Path)-1:]+r.Header.Get("X-Chunk-SHA256")] = true
	}
	fails := 2
	f.before = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != "PUT" {
			return false
		}
		record(r)
		if fails > 0 {
			fails--
			writeFakeError(w, fakeError{500, "internal"})
			return true
		}
		return false
	}
	f.dropAfter("POST", "/commit")
	e.ok("upload", path, "/")
	if tries != 4 || len(sums) != 2 {
		t.Fatalf("%d tries with records %v", tries, sums)
	}
	wantTree(t, "remote", f.tree(), map[string]string{"a": pattern(chunk + 5)})
}

// interruptUpload stops the client at the given chunk, once it has recorded all others in its journal.
func interruptUpload(e *env, f *fakeServer, index string, args ...string) {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	recorded := func() (lines int) {
		journals, _ := filepath.Glob(filepath.Join(e.config, "uploads", "*"))
		for _, name := range journals {
			data, _ := os.ReadFile(name)
			lines += max(0, bytes.Count(data, []byte("\n"))-1)
		}
		return lines
	}
	f.before = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/chunks/"+index) {
			u := f.uploads[must(crypto.ParseID(strings.Split(r.URL.Path, "/")[5]))]
			for deadline := time.Now().Add(10 * time.Second); recorded() < int(u.ChunkCount)-1 && time.Now().Before(deadline); {
				f.mu.Unlock()
				time.Sleep(time.Millisecond)
				f.mu.Lock()
			}
			stopClient(cancel)
		}
		return false
	}
	if got := e.runContext(ctx, strings.NewReader(""), args...); got.code != ExitInterrupted {
		e.t.Fatalf("exit code %d: %s", got.code, got.errOut)
	}
	f.before = nil
}

func TestUploadResume(t *testing.T) {
	e, f := setup(t)
	content := pattern(3*chunk + 1)
	path := e.write("a", content)
	interruptUpload(e, f, "2", "upload", path, "/")
	if got := e.ok("status"); !strings.Contains(got.out, "1 unfinished") {
		t.Fatal(got.out)
	}
	journals, _ := filepath.Glob(filepath.Join(e.config, "uploads", "*"))
	if info := must(os.Stat(journals[0])); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("journal mode %o", info.Mode().Perm())
	}
	f.puts = 0
	e.ok("upload", path, "/")
	if f.puts != 1 {
		t.Fatalf("resuming sent %d chunks", f.puts)
	}
	wantTree(t, "remote", f.tree(), map[string]string{"a": content})
	if left, _ := filepath.Glob(filepath.Join(e.config, "uploads", "*")); len(left) != 0 {
		t.Fatal("the journal was not removed")
	}
}

func TestUploadResumeWithoutLocalHash(t *testing.T) {
	e, f := setup(t)
	path := e.write("a", pattern(3*chunk))
	interruptUpload(e, f, "2", "upload", path, "/")
	journals, _ := filepath.Glob(filepath.Join(e.config, "uploads", "*"))
	lines := strings.SplitAfter(string(must(os.ReadFile(journals[0]))), "\n")
	// Only the header and half of the first hash line survived.
	if err := os.WriteFile(journals[0], []byte(lines[0]+lines[1][:20]), 0o600); err != nil {
		t.Fatal(err)
	}
	f.puts = 0
	e.ok("upload", path, "/")
	if f.puts != 3 {
		t.Fatalf("sent %d chunks, want all 3", f.puts)
	}
	wantTree(t, "remote", f.tree(), map[string]string{"a": pattern(3 * chunk)})
}

func TestUploadRestartsWhenSourceChanged(t *testing.T) {
	e, f := setup(t)
	path := e.write("a", pattern(2*chunk))
	interruptUpload(e, f, "1", "upload", path, "/")
	var old crypto.ID
	for old = range f.uploads {
	}
	e.write("a", "short")
	e.ok("upload", path, "/")
	if f.uploads[old] != nil {
		t.Fatal("the old upload was not cancelled")
	}
	wantTree(t, "remote", f.tree(), map[string]string{"a": "short"})
}

func TestUploadReplacedRecordIsDetected(t *testing.T) {
	e, f := setup(t)
	path := e.write("a", pattern(2*chunk))
	interruptUpload(e, f, "1", "upload", path, "/")
	for _, u := range f.uploads {
		u.chunks[0] = bytes.Clone(u.chunks[0])
		u.chunks[0][0] ^= 1
	}
	e.ok("upload", path, "/")
	wantTree(t, "remote", f.tree(), map[string]string{"a": pattern(2 * chunk)})
}

func TestUploadCommittedButNotAcknowledged(t *testing.T) {
	e, f := setup(t)
	path := e.write("a", "content")
	ctx, cancel := context.WithCancel(context.Background())
	f.after = func(r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/commit") {
			cancel()
			return true
		}
		return false
	}
	if got := e.runContext(ctx, strings.NewReader(""), "upload", path, "/"); got.code != ExitInterrupted {
		t.Fatalf("exit code %d: %s", got.code, got.errOut)
	}
	f.after, f.puts = nil, 0
	e.ok("sync", mkdirLocal(e, "empty"), "/", "--dry-run")
	e.expect(ExitConflict, "upload", path, "/")
	wantTree(t, "remote", f.tree(), map[string]string{"a": "content"})
}

func mkdirLocal(e *env, name string) string {
	e.t.Helper()
	if err := os.MkdirAll(e.path(name), 0o755); err != nil {
		e.t.Fatal(err)
	}
	return e.path(name)
}

func TestUploadDetectsChangeWhileReading(t *testing.T) {
	e, f := setup(t)
	path := e.write("a", pattern(2*chunk))
	f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/chunks/0") {
			later := time.Now().Add(time.Second)
			if err := os.Chtimes(path, later, later); err != nil {
				t.Error(err)
			}
		}
		return false
	}
	if got := e.expect(ExitFailure, "upload", path, "/"); !strings.Contains(got.errOut, "changed while") {
		t.Fatal(got.errOut)
	}
	wantTree(t, "remote", f.tree(), map[string]string{})
	if len(f.uploads) != 0 {
		t.Fatal("the upload was not cancelled")
	}
}

func TestUploadOverwriteRace(t *testing.T) {
	e, f := setup(t)
	f.put("a", "old")
	path := e.write("a", "mine")
	f.before = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == "PUT" {
			f.setContent(f.find("a"), []byte("theirs"))
		}
		return false
	}
	e.expect(ExitConflict, "upload", "--overwrite", path, "/")
	wantTree(t, "remote", f.tree(), map[string]string{"a": "theirs"})
}

func TestUsage(t *testing.T) {
	e := newEnv(t)
	e.expect(ExitUsage)
	e.expect(ExitUsage, "bogus")
	e.expect(ExitUsage, "ls", "--bogus")
	e.expect(ExitUsage, "download")
	e.ok("help")
	e.ok("version")
	e.ok("ls", "-h")
	e.expect(ExitAccess, "ls")
}

func TestUploadLeavesLocalTrashOut(t *testing.T) {
	e, f := setup(t)
	e.write("dir/a", "a")
	e.write("dir/.pavilion-trash/x/old", "deleted")
	e.write("dir/sub/.pavilion-0-1.tmp", "partial")
	e.ok("upload", "-r", e.path("dir"), "/")
	wantTree(t, "remote", f.tree(), map[string]string{"dir/": "", "dir/a": "a", "dir/sub/": ""})
}

func TestDownloadRefusesTrashedFolder(t *testing.T) {
	e, f := setup(t)
	f.mkdir("dir")
	f.put("dir/a", "precious")
	id := "id:" + f.find("dir").ID.String()
	f.trash("dir")
	got := e.expect(ExitFailure, "download", "-r", id, e.path("out"))
	if !strings.Contains(got.errOut, "in the trash") {
		t.Fatalf("stderr = %q", got.errOut)
	}
}

func TestFullServerKeepsNoUnfinishedUpload(t *testing.T) {
	e, f := setup(t)
	source := e.write("a", "a")
	for _, request := range []struct{ method, path string }{{"POST", "/uploads"}, {"PUT", "/chunks/0"}, {"POST", "/commit"}} {
		e.slept = nil
		f.failTimes(1, request.method, request.path, 507, "server_full", nil)
		got := e.expect(ExitQuota, "upload", source, "/")
		if len(e.slept) != 0 || !strings.Contains(got.errOut, "disk of the server is full") {
			t.Fatalf("%v: slept %v, stderr = %q", request, e.slept, got.errOut)
		}
		if len(f.uploads) != 0 {
			t.Fatalf("%v: the upload still takes up space", request)
		}
	}
	e.ok("upload", source, "/")
}

func TestFatalErrorNamesAllFailures(t *testing.T) {
	e, f := setup(t)
	f.put("a", "x")
	a, b := e.write("a", "a"), e.write("dir/b", "b")
	f.failTimes(1, "POST", "/uploads", 413, "quota_exceeded", nil)
	got := e.expect(ExitQuota, "upload", "-r", a, filepath.Dir(b), "/")
	if strings.Count(got.errOut, a+":") != 1 || strings.Count(got.errOut, b+":") != 1 {
		t.Fatalf("stderr = %q", got.errOut)
	}
}
