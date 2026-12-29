package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"pavilion/server/internal/files"
	"pavilion/server/internal/storage"
	"pavilion/server/internal/uploads"
)

func (c *cloud) used(u testCaller) int64 {
	c.t.Helper()
	return c.count(`SELECT used_bytes FROM users WHERE id = ?`, u.id)
}

func TestMetadataCountsTowardsQuota(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	c.exec(`UPDATE users SET quota_bytes = 10000`)
	body := folderBody(testID(), nil)
	c.want(200, u, "POST", "/nodes", body)
	if got := c.used(u); got != 1024+62+286 {
		t.Fatalf("a folder counts %d bytes", got)
	}
	big := folderBody(testID(), nil)
	big["meta_envelope"] = symmetric(32768)
	if r := c.call(u, "POST", "/nodes", big); r.code() != "quota_exceeded" {
		t.Fatalf("folder = %d %s", r.status, r.body)
	}
	path := "/nodes/" + body["id"].(string)
	if r := c.call(u, "PATCH", path, obj{"revision": 1, "meta_envelope": symmetric(32768)}); r.code() != "quota_exceeded" {
		t.Fatalf("rename = %d %s", r.status, r.body)
	}
	c.exec(`UPDATE users SET quota_bytes = 1`)
	c.want(200, u, "PATCH", path, obj{"revision": 1, "meta_envelope": symmetric(256)})
	if r := c.call(u, "POST", "/uploads", newTestFile(testID()).body(nil)); r.code() != "quota_exceeded" {
		t.Fatalf("empty upload = %d %s", r.status, r.body)
	}
	if e, _ := os.ReadDir(c.uploads); len(e) != 1 {
		t.Fatalf("a refused upload left files: %v", e)
	}
	c.exec(`UPDATE users SET quota_bytes = 0`)
	f := c.file(u, nil)
	c.exec(`UPDATE users SET quota_bytes = 1`)
	if r := c.call(u, "POST", "/nodes/"+f.node+"/copy", copyBody(f, nil)); r.code() != "quota_exceeded" {
		t.Fatalf("copy = %d %s", r.status, r.body)
	}
}

func TestCountLimits(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	c.exec(`UPDATE users SET node_count = ?`, files.MaxNodes)
	for path, body := range map[string]obj{"/nodes": folderBody(testID(), nil), "/uploads": newTestFile(testID(), 100).body(nil),
		"/nodes/" + f.node + "/copy": copyBody(f, nil)} {
		if r := c.call(u, "POST", path, body); r.code() != "quota_exceeded" {
			t.Errorf("%s = %d %s", path, r.status, r.body)
		}
	}
	c.want(200, u, "POST", "/uploads", newTestFile(f.node, 100).body(nil))

	c.exec(`UPDATE users SET node_count = 1`)
	c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 999)
		INSERT INTO uploads SELECT 'x' || i, ?, 'n', NULL, 65536, 0, 0, 0, 1 << 60 FROM n`, u.id)
	if r := c.call(u, "POST", "/uploads", newTestFile(testID(), 100).body(nil)); r.code() != "quota_exceeded" {
		t.Fatalf("open uploads = %d %s", r.status, r.body)
	}
}

func TestRefusedUploadKeepsForeignDirectory(t *testing.T) {
	c := newCloud(t)
	u, eve := c.user("anna"), c.user("eve")
	f := newTestFile(testID(), 100)
	c.want(200, u, "POST", "/uploads", f.body(nil))
	c.want(409, eve, "POST", "/uploads", f.body(nil))
	c.exec(`DELETE FROM sessions WHERE user_id = ?`, eve.id)
	if r := c.call(eve, "POST", "/uploads", f.body(nil)); r.status == 200 {
		t.Fatal("a signed-out caller created an upload")
	}
	if r := c.put(u, f.content, 0, f.records[0]); r.status != 204 {
		t.Fatalf("chunk = %d %s", r.status, r.body)
	}
}

func TestRevokedCallerCannotWrite(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	folder := c.folder(u, nil)
	open := newTestFile(testID(), 100)
	c.want(200, u, "POST", "/uploads", open.body(nil))
	before := c.used(u)
	c.exec(`UPDATE users SET disabled = 1`)
	for path, body := range map[string]obj{
		"POST /nodes": folderBody(testID(), nil), "PATCH /nodes/" + f.node: {"revision": 1, "starred": true},
		"POST /nodes/" + f.node + "/copy": copyBody(f, nil), "POST /nodes/" + folder + "/trash": nil,
		"POST /nodes/" + folder + "/restore": nil, "DELETE /nodes/" + folder: nil, "POST /trash/empty": {"before": time.Now().UnixMilli()},
		"POST /uploads": newTestFile(testID(), 100).body(nil), "DELETE /uploads/" + open.content: nil,
		"POST /shares": {"id": testID(), "type": "link", "envelope": symmetric(32), "items": shareItems(f.node)},
	} {
		method, path, _ := strings.Cut(path, " ")
		if r := c.call(u, method, path, body); r.status < 400 {
			t.Errorf("%s %s = %d", method, path, r.status)
		}
	}
	if r := c.put(u, open.content, 0, open.records[0]); r.status < 400 {
		t.Errorf("chunk = %d", r.status)
	}
	if e, _ := os.ReadDir(filepath.Join(c.uploads, open.content)); len(e) != 0 || c.used(u) != before {
		t.Fatal("a revoked caller changed something")
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestParallelChunksAreLimited(t *testing.T) {
	c := newCloud(t)
	u, other := c.user("anna"), c.user("bob")
	f := newTestFile(testID(), 100)
	c.want(200, u, "POST", "/uploads", f.body(nil))
	const limit = 8
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan int)
	for range limit {
		go func() {
			sent := false
			body := readerFunc(func(p []byte) (int, error) {
				if !sent {
					sent = true
					return copy(p, f.records[0][:50]), nil
				}
				started <- struct{}{}
				<-release
				return 0, io.ErrUnexpectedEOF
			})
			done <- c.raw(u, "PUT", "/uploads/"+f.content+"/chunks/0", http.Header{"X-Chunk-Sha256": {strings.Repeat("0", 64)}}, body).status
		}()
	}
	for range limit {
		<-started
	}
	sum := sha256.Sum256(f.records[0])
	r := httptest.NewRequest("PUT", "https://cloud.example"+InternalPrefix+"/uploads/"+f.content+"/chunks/0", bytes.NewReader(f.records[0]))
	r.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), testCallerKey{}, u)))
	if w.Code != 429 || w.Header().Get("Retry-After") != "1" || !strings.Contains(w.Body.String(), "rate_limited") {
		t.Errorf("ninth chunk = %d %v %s", w.Code, w.Header(), w.Body)
	}
	g := newTestFile(testID(), 100)
	c.send(other, g, nil)
	temp := filepath.Join(c.uploads, ".tmp")
	if e, _ := os.ReadDir(temp); len(e) != limit {
		t.Errorf("%d temporary files", len(e))
	}
	close(release)
	for range limit {
		if status := <-done; status != 400 {
			t.Errorf("aborted chunk = %d", status)
		}
	}
	if e, _ := os.ReadDir(temp); len(e) != 0 {
		t.Fatalf("aborted requests left %d files", len(e))
	}
	if r := c.put(u, f.content, 0, f.records[0]); r.status != 204 {
		t.Fatalf("slots were not released: %d", r.status)
	}
}

func TestMissingContentIsGone(t *testing.T) {
	var logs bytes.Buffer
	c := newCloud(t)
	public, _ := url.Parse("https://cloud.example")
	rt := NewRouter(Options{PublicURL: public, Log: c.log, Web: http.NotFoundHandler(), Health: c.db.Ping})
	rt.Internal.Use(injectCaller)
	registerFiles(rt, &Deps{Log: slog.New(slog.NewTextHandler(&logs, nil)), DB: c.db, Store: c.store, Settings: c.settings})
	c.handler = rt.Handler()
	u := c.user("anna")
	f := c.file(u, nil)
	if err := c.store.Delete(f.content); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if r := c.call(u, "GET", f.chunk(0), nil); r.status != 410 || r.code() != "gone" {
			t.Fatalf("got %d %s", r.status, r.body)
		}
	}
	if n := strings.Count(logs.String(), f.content); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, logs.String())
	}
	// New content makes the file usable again.
	next := newTestFile(f.node, 100)
	c.send(u, next, nil)
	c.want(200, u, "POST", "/uploads/"+next.content+"/commit", next.commit(1))
}

// discard keeps only the size and the highest heap use seen while a response is written.
type discard struct {
	header http.Header
	size   int
	peak   uint64
}

func (d *discard) Header() http.Header { return d.header }
func (d *discard) WriteHeader(int)     {}
func (d *discard) Write(p []byte) (int, error) {
	d.size += len(p)
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	d.peak = max(d.peak, m.HeapAlloc)
	return len(p), nil
}

func TestListUsesBoundedMemory(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000)
		INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at)
		SELECT printf('%032x', i), ?, 'folder', zeroblob(62), zeroblob(40000), 0, 0 FROM n`, u.id)
	r := httptest.NewRequest("GET", "https://cloud.example"+InternalPrefix+"/nodes?view=all", nil)
	r = r.WithContext(context.WithValue(r.Context(), testCallerKey{}, u))
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	w := &discard{header: http.Header{}}
	c.handler.ServeHTTP(w, r)
	if w.size < 50<<20 {
		t.Fatalf("response has %d bytes", w.size)
	}
	if grown := int64(w.peak) - int64(m.HeapAlloc); grown > 10<<20 {
		t.Fatalf("heap grew by %d MiB for %d MiB", grown>>20, w.size>>20)
	}
	if got := c.ids(u, "view=all"); len(got) != 1000 {
		t.Fatalf("%d nodes", len(got))
	}
}

func TestSpoolLimits(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 40)
		INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at)
		SELECT printf('%032x', i), ?, 'folder', zeroblob(62), zeroblob(60000), 0, 0 FROM n`, u.id)
	small := c.user("bob")
	c.folder(small, nil)
	d := &Deps{Log: c.log, DB: c.db, Store: c.store, Settings: c.settings}
	h := nodeHandlers{files.NewService(c.db, c.store, c.log), nil, d}
	list := func(u testCaller) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://cloud.example/nodes?view=all", nil)
		r = r.WithContext(context.WithValue(r.Context(), testCallerKey{}, u))
		w := httptest.NewRecorder()
		injectCaller(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := h.list(w, r); err != nil {
				WriteError(w, r, c.log, err)
			}
		})).ServeHTTP(w, r)
		return w
	}
	if w := list(u); w.Code != 200 || w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) || w.Body.Len() < 2<<20 {
		t.Fatalf("long list = %d %v", w.Code, w.Header())
	}
	full := list(u).Body.String()
	busy := func(what string) {
		t.Helper()
		if w := list(u); w.Code != 429 || w.Header().Get("Retry-After") == "" {
			t.Fatalf("%s = %d", what, w.Code)
		}
		if w := list(small); w.Code != 200 {
			t.Fatalf("%s: a short list needs no file, got %d", what, w.Code)
		}
	}

	// Two long lists of the same user are still being sent.
	var releases []func()
	for range userFiles {
		release, ok := d.spool.files.Try(u.id)
		if !ok {
			t.Fatal("no free slot")
		}
		releases = append(releases, release)
	}
	busy("third long list")
	for _, release := range releases {
		release()
	}

	d.spool.budget = func(int64) int64 { return 8 << 20 }
	for _, other := range []string{"x", "y"} {
		if err := d.spool.reserve(other, 0, 4<<20); err != nil {
			t.Fatal(err)
		}
	}
	busy("budget used by others")
	d.spool.free("x", 4<<20)
	d.spool.free("y", 4<<20)
	if err := d.spool.reserve(u.id, 0, 4<<20); err != nil {
		t.Fatal(err)
	}
	busy("own half of the budget used")
	d.spool.free(u.id, 4<<20)

	direct := func(what string) {
		t.Helper()
		if w := list(u); w.Code != 200 || w.Header().Get("Content-Length") != "" || w.Body.String() != full {
			t.Fatalf("%s = %d, %d of %d bytes", what, w.Code, w.Body.Len(), len(full))
		}
	}
	// The first piece fits into the file, the next one does not.
	d.spool.budget = func(int64) int64 { return 5 << 19 }
	direct("list beyond the budget")
	release, _ := d.spool.directUser.Try(u.id)
	busy("second direct list")
	release()
	d.spool.budget = func(int64) int64 { return maxSpoolBytes }
	d.spool.dir = filepath.Join(d.spool.dir, "missing")
	direct("list without a temporary file")

	e, _ := os.ReadDir(c.store.TempDir())
	if len(e)+len(d.spool.direct)+len(d.spool.users) != 0 || d.spool.used != 0 {
		t.Fatalf("left behind: %v, %d bytes", e, d.spool.used)
	}
}

func TestFailedDirectListCutsConnection(t *testing.T) {
	c := newCloud(t)
	s := newSpooler(filepath.Join(t.TempDir(), "missing"), maxSpoolBytes)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), testCallerKey{}, testCaller{id: "u"}))
		injectCaller(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := s.send(w, r, "u", func(_ context.Context, out io.Writer) error {
				for range 3 {
					if _, err := out.Write(make([]byte, 600<<10)); err != nil {
						return err
					}
				}
				return io.ErrUnexpectedEOF
			}); err != nil {
				WriteError(w, r, c.log, err)
			}
		})).ServeHTTP(w, r)
	}))
	defer srv.Close()
	res, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if n, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Fatalf("a failed list looks complete after %d bytes", n)
	}
	if len(s.direct) != 0 {
		t.Fatal("the slot is still taken")
	}
}

// Two readers that never take their long lists must not stop the same user from browsing.
func TestOwnSlowListsLeaveBrowsing(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	folder := c.folder(u, nil)
	c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 200)
		INSERT INTO nodes (id, user_id, parent_id, kind, key_envelope, meta_envelope, created_at, updated_at)
		SELECT lower(hex(randomblob(16))), ?, ?, 'folder', zeroblob(62), zeroblob(65000), 0, 0 FROM n`, u.id, folder)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), testCallerKey{}, u)))
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	for range userFiles {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprint(conn, "GET /api/v1/nodes?view=all HTTP/1.1\r\nHost: cloud.example\r\n\r\n")
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		if _, err := conn.Read(make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.ids(u, "parent=root"); len(got) != 1 {
		t.Fatalf("root = %v", got)
	}
	if status := c.call(u, "GET", "/nodes?view=all", nil).status; status != 429 {
		t.Fatalf("third long list = %d", status)
	}
}

func TestSlowListReaders(t *testing.T) {
	c := newCloud(t)
	users := map[string]testCaller{}
	for _, name := range []string{"a", "b", "c", "d", "victim"} {
		users[name] = c.user(name)
	}
	for _, name := range []string{"a", "b", "c", "d"} {
		c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 200)
			INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at)
			SELECT lower(hex(randomblob(16))), ?, 'folder', zeroblob(62), zeroblob(65000), 0, 0 FROM n`, users[name].id)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), testCallerKey{}, users[r.Header.Get("X-User")])))
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	for _, name := range []string{"a", "a", "b", "b", "c", "c", "d", "d"} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "GET /api/v1/nodes?view=all HTTP/1.1\r\nHost: cloud.example\r\nX-User: %s\r\n\r\n", name)
		// The first byte arrives once the list is spooled; the rest is never read.
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		if _, err := conn.Read(make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
	}
	if n := c.db.Bulk().Stats().InUse; n != 0 {
		t.Fatalf("%d connections are held by slow readers", n)
	}
	if got := c.ids(users["victim"], "view=all"); len(got) != 0 {
		t.Fatalf("victim sees %v", got)
	}
	var busy, log, moved int
	if err := c.db.Write(t.Context(), func(*sql.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := sql.Open("sqlite", "file:"+filepath.Join(filepath.Dir(c.objects), "db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer checkpoint.Close()
	if err := checkpoint.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &log, &moved); err != nil || busy != 0 {
		t.Fatalf("checkpoint is blocked: %d, %v", busy, err)
	}
}

func TestNodeChangesAreLimited(t *testing.T) {
	calls := 0
	h := limitNodeChanges()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	last := 0
	for range nodeChangeBurst + 2000 {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
		if last = w.Code; last == 429 {
			if w.Header().Get("Retry-After") != "1" {
				t.Fatalf("Retry-After = %q", w.Header().Get("Retry-After"))
			}
			break
		}
	}
	if last != 429 || calls < nodeChangeBurst {
		t.Fatalf("status %d after %d changes", last, calls)
	}
}

// TestCountersMatchRecount runs a random mix of all operations that change used_bytes or node_count.
func TestCountersMatchRecount(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	guest := s.member("guest")
	seed := rand.Uint64()
	t.Log("seed", seed)
	rnd := rand.New(rand.NewPCG(seed, 0))
	store, err := storage.New(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	jobs := uploads.NewService(s.db, store, s.settings, slog.New(slog.DiscardHandler))
	version := 1

	put := func(f testFile) {
		p.want(200, "POST", "/uploads", f.body(nil))
		for i, rec := range f.records {
			sum := sha256.Sum256(rec)
			r := p.request("PUT", "/uploads/"+f.content+"/chunks/"+strconv.Itoa(i), nil)
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(rec)), int64(len(rec))
			r.Header.Set("Content-Type", "application/octet-stream")
			r.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
			if code, text := p.send(r); code != 204 {
				t.Fatalf("chunk = %d %s", code, text)
			}
		}
	}
	newFile := func(node string) testFile {
		sizes := [][]int{{}, {60}, {fullRecord, 40}}[rnd.IntN(3)]
		return newTestFile(node, sizes...)
	}
	nodes := func(view, kind string) (out []obj) {
		for _, n := range p.want(200, "GET", "/nodes?view="+view, nil)["nodes"].([]any) {
			if kind == "" || n.(obj)["kind"] == kind {
				out = append(out, n.(obj))
			}
		}
		rnd.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
		return out
	}
	onFile := func(fn func(id string, n obj)) func() {
		return func() {
			if list := nodes("all", "file"); len(list) > 0 {
				fn(list[0]["id"].(string), list[0])
			}
		}
	}
	commit := func(f testFile, revision any) {
		body := f.commit(revision)
		body["meta_envelope"] = symmetric(256 << rnd.IntN(3))
		if revision == nil {
			body["vault_version"] = version
		}
		put(f)
		p.want(200, "POST", "/uploads/"+f.content+"/commit", body)
	}
	steps := []func(){
		func() {
			var parent any
			if list := nodes("all", "folder"); len(list) > 0 && rnd.IntN(2) == 0 {
				parent = list[0]["id"]
			}
			body := folderBody(testID(), parent)
			body["vault_version"] = version
			p.want(200, "POST", "/nodes", body)
		},
		func() { commit(newFile(testID()), nil) },
		onFile(func(id string, n obj) { commit(newFile(id), n["revision"]) }),
		onFile(func(id string, n obj) {
			body := copyBody(testFile{node: id, content: n["content"].(obj)["id"].(string)}, nil)
			body["vault_version"] = version
			p.want(200, "POST", "/nodes/"+id+"/copy", body)
		}),
		onFile(func(id string, n obj) {
			p.want(200, "PATCH", "/nodes/"+id, obj{"revision": n["revision"], "meta_envelope": symmetric(256 << rnd.IntN(3))})
		}),
		func() {
			f := newFile(testID())
			put(f)
			p.want(204, "DELETE", "/uploads/"+f.content, nil)
		},
		func() {
			f := newFile(testID())
			put(f)
			if rnd.IntN(2) == 0 {
				s.exec(`UPDATE uploads SET expires_at = 1 WHERE content_id = ?`, f.content)
				if err := jobs.Expire(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
		},
		func() {
			if list := nodes("all", ""); len(list) > 0 {
				p.want(200, "POST", "/nodes/"+list[0]["id"].(string)+"/trash", nil)
			}
		},
		func() {
			list := nodes("trash", "")
			if len(list) == 0 {
				return
			}
			switch id := list[0]["id"].(string); rnd.IntN(4) {
			case 0:
				p.want(204, "POST", "/trash/empty", obj{"before": time.Now().UnixMilli()})
			case 1:
				p.want(200, "POST", "/nodes/"+id+"/restore", nil)
			default:
				p.want(204, "DELETE", "/nodes/"+id, nil)
			}
		},
		onFile(func(id string, _ obj) {
			if s.number(`SELECT count(*) FROM events WHERE type = 'share_created'`) > 8 {
				return
			}
			share := testID()
			body := obj{"id": share, "type": "link", "envelope": symmetric(32), "items": shareItems(id)}
			if rnd.IntN(2) == 0 {
				body["type"], body["recipient_id"], body["envelope"] = "user", guest.id, hpke()
			}
			p.want(200, "POST", "/shares", body)
			if rnd.IntN(3) == 0 {
				p.want(204, "DELETE", "/shares/"+share, nil)
			}
		}),
	}
	rotate := func() {
		var ids []string
		for _, n := range p.want(200, "GET", "/vault/keys", nil)["nodes"].([]any) {
			ids = append(ids, n.(obj)["id"].(string))
		}
		body := p.rotation(version, ids...)
		p.want(204, "POST", "/vault/rotate", body)
		p.authKey = body["auth_key"].(string)
		version++
	}
	check := func(i int) {
		t.Helper()
		counts, err := files.Recount(t.Context(), s.db.Read())
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range counts {
			if !x.Correct() {
				t.Fatalf("after step %d: %+v", i, x)
			}
		}
	}
	for i := range 150 {
		if i == 60 || i == 120 {
			rotate()
		} else {
			steps[rnd.IntN(len(steps))]()
		}
		check(i)
	}
	if s.number(`SELECT node_count FROM users WHERE id = ?`, p.id) == 0 || s.number(`SELECT count(*) FROM events WHERE type = 'share_created'`) == 0 {
		t.Fatal("the mix did nothing")
	}
}

func TestDepthLimit(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	chain := func(length int, parent any) (ids []string) {
		for range length {
			id := c.folder(u, parent)
			ids, parent = append(ids, id), id
		}
		return ids
	}
	deep := chain(files.MaxDepth, nil)
	last := deep[len(deep)-1]
	c.want(400, u, "POST", "/nodes", folderBody(testID(), last))
	c.want(400, u, "POST", "/uploads", newTestFile(testID(), 10).body(last))
	move := func(status int, id string, parent any) {
		t.Helper()
		n := c.want(200, u, "GET", "/nodes/"+id, nil)
		c.want(status, u, "PATCH", "/nodes/"+id, obj{"revision": n["revision"], "parent_id": parent})
	}
	pair := chain(2, nil)
	move(400, pair[0], deep[len(deep)-2])
	move(200, pair[0], deep[len(deep)-3])
	move(200, pair[0], nil)
	// Trashed folders inside a moved one count too, because they can be restored.
	c.want(200, u, "POST", "/nodes/"+pair[1]+"/trash", nil)
	move(400, pair[0], deep[len(deep)-2])
	// A tree from before the limit can still be changed without getting deeper.
	c.exec(`UPDATE nodes SET parent_id = ? WHERE id = ?`, last, pair[0])
	move(200, pair[0], last)
	move(200, pair[0], nil)
}
