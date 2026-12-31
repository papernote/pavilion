package api

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

const testChunk = 65536

type cloud struct {
	t        *testing.T
	handler  http.Handler
	db       *database.DB
	store    *storage.Store
	settings *admin.SettingsStore
	log      *slog.Logger
	path     string
	objects  string
	uploads  string
}

// testCaller is what the test middleware turns into a Principal.
type testCaller struct {
	id     string
	scopes []identity.Scope
	token  bool
}

type testCallerKey struct{}

func injectCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, ok := r.Context().Value(testCallerKey{}).(testCaller); ok && c.id != "" {
			p := identity.Principal{UserID: c.id, DeviceID: "d" + c.id, SessionID: "s" + c.id}
			if c.token {
				p.SessionID, p.TokenID, p.Scopes = "", "t"+c.id, c.scopes
			}
			r = r.WithContext(identity.With(r.Context(), p))
		}
		next.ServeHTTP(w, r)
	})
}

func newCloud(t *testing.T) *cloud {
	t.Helper()
	dir := t.TempDir()
	c := &cloud{t: t, path: filepath.Join(dir, "db"), objects: filepath.Join(dir, "objects"), uploads: filepath.Join(dir, "uploads"),
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var err error
	if c.db, err = database.Open(t.Context(), c.path, filepath.Join(dir, "backups")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.db.Close() })
	if c.store, err = storage.New(c.objects, c.uploads); err != nil {
		t.Fatal(err)
	}
	c.settings = admin.NewSettingsStore(c.db)
	c.serve()
	return c
}

func (c *cloud) serve() {
	public, _ := url.Parse("https://cloud.example")
	rt := NewRouter(Options{PublicURL: public, Log: c.log, Web: http.NotFoundHandler(), Health: c.db.Ping})
	rt.Internal.Use(injectCaller)
	rt.External.Use(injectCaller)
	registerFiles(rt, &Deps{Log: c.log, DB: c.db, Store: c.store, Settings: c.settings})
	c.handler = rt.Handler()
}

func testID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func symmetric(n int) string {
	b := make([]byte, 30+n)
	rand.Read(b)
	b[0], b[1] = 1, 1
	return b64(b)
}

func testPoint() []byte {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	return k.PublicKey().Bytes()
}

func testPublicKey() []byte {
	k, err := mlkem.GenerateKey1024()
	if err != nil {
		panic(err)
	}
	return append(testPoint(), k.EncapsulationKey().Bytes()...)
}

func hpke() string {
	return b64(slices.Concat([]byte{1, 3}, make([]byte, mlkem.CiphertextSize1024), testPoint(), make([]byte, 48)))
}

func (c *cloud) exec(query string, args ...any) {
	c.t.Helper()
	if err := c.db.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	}); err != nil {
		c.t.Fatal(err)
	}
}

func (c *cloud) count(query string, args ...any) int64 {
	c.t.Helper()
	var n int64
	if err := c.db.Read().QueryRow(query, args...).Scan(&n); err != nil {
		c.t.Fatal(err)
	}
	return n
}

func (c *cloud) user(name string) testCaller {
	c.t.Helper()
	id := testID()
	c.exec(`INSERT INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope,
		vault_recovery_envelope, account_public_key, account_private_envelope, created_at)
		VALUES (?, ?, 'user', '', '', x'', x'', x'', ?, x'', 0)`, id, name, testPublicKey())
	c.exec(`INSERT INTO devices (id, user_id, name, kind, public_key, envelope, created_at, last_seen_at)
		VALUES ('d' || ?1, ?1, '', 'web', x'', x'', 0, 0)`, id)
	c.exec(`INSERT INTO sessions (id, token_hash, csrf_token, user_id, device_id, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES ('s' || ?1, CAST(?1 AS BLOB), '', ?1, 'd' || ?1, 0, 0, 1 << 60, '', '')`, id)
	c.exec(`INSERT INTO api_tokens (id, user_id, device_id, name, secret_hash, created_at) VALUES ('t' || ?1, ?1, 'd' || ?1, '', x'', 0)`, id)
	return testCaller{id: id}
}

func (u testCaller) with(scopes ...identity.Scope) testCaller {
	return testCaller{id: u.id, scopes: scopes, token: true}
}

type obj = map[string]any

type cloudReply struct {
	status int
	body   []byte
	obj    obj
}

func (r cloudReply) code() string {
	e, _ := r.obj["error"].(obj)
	s, _ := e["code"].(string)
	return s
}

func (c *cloud) raw(u testCaller, method, path string, header http.Header, body io.Reader) cloudReply {
	r := httptest.NewRequest(method, "https://cloud.example"+InternalPrefix+path, body)
	if u.token {
		r = httptest.NewRequest(method, "https://cloud.example"+ExternalPrefix+path, body)
	}
	for k, v := range header {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), testCallerKey{}, u)))
	out := cloudReply{status: w.Code, body: w.Body.Bytes()}
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		json.Unmarshal(out.body, &out.obj)
	}
	return out
}

func (c *cloud) call(u testCaller, method, path string, body obj) cloudReply {
	raw, _ := json.Marshal(body)
	return c.raw(u, method, path, http.Header{"Content-Type": {"application/json"}}, bytes.NewReader(raw))
}

func (c *cloud) want(status int, u testCaller, method, path string, body obj) obj {
	c.t.Helper()
	r := c.call(u, method, path, body)
	if r.status != status {
		c.t.Fatalf("%s %s = %d %s, want %d", method, path, r.status, r.body, status)
	}
	return r.obj
}

func (c *cloud) folder(u testCaller, parent any) string {
	c.t.Helper()
	id := testID()
	c.want(200, u, "POST", "/nodes", folderBody(id, parent))
	return id
}

func folderBody(id string, parent any) obj {
	return obj{"id": id, "parent_id": parent, "vault_version": 1, "key_envelope": symmetric(32), "meta_envelope": symmetric(256)}
}

// testFile is an upload in progress together with its records.
type testFile struct {
	content, node string
	records       [][]byte
	size          int
}

func newTestFile(node string, sizes ...int) testFile {
	f := testFile{content: testID(), node: node}
	for _, n := range sizes {
		rec := make([]byte, n)
		rand.Read(rec)
		f.records = append(f.records, rec)
		f.size += n
	}
	return f
}

func (f testFile) body(parent any) obj {
	return obj{"content_id": f.content, "node_id": f.node, "parent_id": parent,
		"chunk_size": testChunk, "chunk_count": len(f.records), "encrypted_size": f.size}
}

func (f testFile) root() string {
	h := sha256.New()
	for _, r := range f.records {
		sum := sha256.Sum256(r)
		h.Write(sum[:])
	}
	return b64(h.Sum(nil))
}

func (f testFile) commit(revision any) obj {
	out := obj{"records_root": f.root(), "meta_envelope": symmetric(256), "content_key_envelope": symmetric(32), "manifest_envelope": symmetric(56)}
	if revision == nil {
		out["key_envelope"], out["vault_version"] = symmetric(32), 1
	} else {
		out["revision"] = revision
	}
	return out
}

// setChunk turns a request into the upload of one record.
func setChunk(r *http.Request, rec []byte) {
	sum := sha256.Sum256(rec)
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(rec)), int64(len(rec))
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
}

func (c *cloud) put(u testCaller, id string, index int, rec []byte) cloudReply {
	sum := sha256.Sum256(rec)
	return c.raw(u, "PUT", "/uploads/"+id+"/chunks/"+strconv.Itoa(index), http.Header{"X-Chunk-Sha256": {hex.EncodeToString(sum[:])}}, bytes.NewReader(rec))
}

func (c *cloud) send(u testCaller, f testFile, parent any) {
	c.t.Helper()
	c.want(200, u, "POST", "/uploads", f.body(parent))
	for i, rec := range f.records {
		if r := c.put(u, f.content, i, rec); r.status != 204 {
			c.t.Fatalf("chunk %d = %d %s", i, r.status, r.body)
		}
	}
}

func (c *cloud) file(u testCaller, parent any, sizes ...int) testFile {
	c.t.Helper()
	if sizes == nil {
		sizes = []int{100}
	}
	f := newTestFile(testID(), sizes...)
	c.send(u, f, parent)
	c.want(200, u, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
	return f
}

func (f testFile) chunk(index int) string {
	return "/nodes/" + f.node + "/content/" + f.content + "/chunks/" + strconv.Itoa(index)
}

func (c *cloud) ids(u testCaller, query string) []string {
	c.t.Helper()
	var out []string
	for _, n := range c.want(200, u, "GET", "/nodes?"+query, nil)["nodes"].([]any) {
		out = append(out, n.(obj)["id"].(string))
	}
	slices.Sort(out)
	return out
}

func (c *cloud) wantIDs(u testCaller, query string, want ...string) {
	c.t.Helper()
	slices.Sort(want)
	if got := c.ids(u, query); !slices.Equal(got, want) {
		c.t.Fatalf("%s = %v, want %v", query, got, want)
	}
}

func copyBody(f testFile, parent any) obj {
	return obj{"id": testID(), "parent_id": parent, "content_id": f.content, "vault_version": 1,
		"key_envelope": symmetric(32), "meta_envelope": symmetric(256), "content_key_envelope": symmetric(32)}
}

func TestFolderCreate(t *testing.T) {
	c := newCloud(t)
	u, other := c.user("anna"), c.user("bob")
	body := folderBody(testID(), nil)
	first := c.want(200, u, "POST", "/nodes", body)
	if again := c.want(200, u, "POST", "/nodes", body); again["created_at"] != first["created_at"] || again["revision"] != 1.0 {
		t.Fatalf("retry = %v", again)
	}
	c.want(409, other, "POST", "/nodes", body)
	changed := folderBody(body["id"].(string), nil)
	c.want(409, u, "POST", "/nodes", changed)

	foreign := c.folder(other, nil)
	c.want(404, u, "POST", "/nodes", folderBody(testID(), foreign))
	c.want(404, u, "POST", "/nodes", folderBody(testID(), testID()))
	c.want(409, u, "POST", "/nodes", folderBody(testID(), c.file(u, nil).node))
	stale := folderBody(testID(), nil)
	stale["vault_version"] = 2
	c.want(409, u, "POST", "/nodes", stale)
	for field, value := range map[string]any{"id": "x", "parent_id": "../x", "key_envelope": symmetric(31), "meta_envelope": b64([]byte{2, 1}), "extra": 1} {
		bad := folderBody(testID(), nil)
		bad[field] = value
		c.want(400, u, "POST", "/nodes", bad)
	}
	c.want(401, testCaller{}, "GET", "/nodes?view=all", nil)
	c.want(400, u, "GET", "/nodes", nil)
	c.want(400, u, "GET", "/nodes?view=nope", nil)
	c.want(400, u, "GET", "/nodes?view=all&parent=root", nil)
}

func TestTreeAndTrash(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	a := c.folder(u, nil)
	b := c.folder(u, a)
	d := c.folder(u, b)
	f := c.file(u, d)
	c.wantIDs(u, "parent=root", a)
	c.wantIDs(u, "parent="+a, b)
	c.wantIDs(u, "view=all", a, b, d, f.node)
	c.wantIDs(u, "view=recent", f.node)
	c.wantIDs(u, "view=starred")
	c.want(200, u, "PATCH", "/nodes/"+f.node, obj{"revision": 1, "starred": true})
	c.wantIDs(u, "view=starred", f.node)

	for _, target := range []string{a, b, d, f.node} {
		c.want(409, u, "PATCH", "/nodes/"+a, obj{"revision": 1, "parent_id": target})
	}
	c.want(400, u, "PATCH", "/nodes/"+a, obj{"revision": 1})
	c.want(409, u, "PATCH", "/nodes/"+a, obj{"revision": 2, "starred": true})
	moved := c.want(200, u, "PATCH", "/nodes/"+d, obj{"revision": 1, "parent_id": nil})
	if moved["parent_id"] != nil || moved["revision"] != 2.0 {
		t.Fatalf("moved = %v", moved)
	}
	renamed := c.want(200, u, "PATCH", "/nodes/"+d, obj{"revision": 2, "meta_envelope": symmetric(256)})
	if renamed["parent_id"] != nil {
		t.Fatal("rename moved the folder")
	}
	c.want(200, u, "PATCH", "/nodes/"+d, obj{"revision": 3, "parent_id": b})

	c.want(409, u, "DELETE", "/nodes/"+b, nil)
	c.want(200, u, "POST", "/nodes/"+f.node+"/trash", nil)
	trashed := c.want(200, u, "POST", "/nodes/"+b+"/trash", nil)
	if again := c.want(200, u, "POST", "/nodes/"+b+"/trash", nil); again["revision"] != trashed["revision"] {
		t.Fatal("repeated trash changed the node")
	}
	c.wantIDs(u, "view=trash", b)
	c.wantIDs(u, "view=all", a)
	c.wantIDs(u, "view=recent")
	c.wantIDs(u, "view=starred")
	c.wantIDs(u, "parent="+a)
	c.want(404, u, "GET", "/nodes?parent="+d, nil)
	if n := c.want(200, u, "GET", "/nodes/"+d, nil); n["trashed_at"] != trashed["trashed_at"] {
		t.Fatalf("descendant = %v", n)
	}

	c.want(409, u, "PATCH", "/nodes/"+d, obj{"revision": 4, "starred": true})
	c.want(409, u, "PATCH", "/nodes/"+a, obj{"revision": 1, "parent_id": d})
	c.want(409, u, "POST", "/nodes", folderBody(testID(), d))
	c.want(409, u, "POST", "/nodes/"+f.node+"/copy", copyBody(f, nil))
	c.want(409, u, "POST", "/uploads", newTestFile(f.node, 100).body(nil))
	c.want(409, u, "POST", "/uploads", newTestFile(testID(), 100).body(d))

	// The file was trashed on its own, so it stays in the trash when its folder returns.
	if n := c.want(200, u, "POST", "/nodes/"+b+"/restore", nil); n["parent_id"] != a || n["trashed_at"] != nil {
		t.Fatalf("restored = %v", n)
	}
	c.wantIDs(u, "view=trash", f.node)
	c.wantIDs(u, "view=all", a, b, d)
	c.want(200, u, "POST", "/nodes/"+d+"/trash", nil)
	if n := c.want(200, u, "POST", "/nodes/"+f.node+"/restore", nil); n["parent_id"] != nil {
		t.Fatalf("file did not go to the root: %v", n)
	}
	c.want(200, u, "POST", "/nodes/"+a+"/trash", nil)
	c.want(204, u, "DELETE", "/nodes/"+a, nil)
	c.want(404, u, "GET", "/nodes/"+d, nil)
	c.wantIDs(u, "view=all", f.node)
	trashedAt := int64(c.want(200, u, "POST", "/nodes/"+f.node+"/trash", nil)["trashed_at"].(float64))
	c.want(400, u, "POST", "/trash/empty", obj{})
	c.want(204, u, "POST", "/trash/empty", obj{"before": trashedAt - 1})
	c.wantIDs(u, "view=trash", f.node)
	c.want(204, u, "POST", "/trash/empty", obj{"before": trashedAt})
	c.want(204, u, "POST", "/trash/empty", obj{"before": trashedAt})
	if c.count(`SELECT count(*) FROM nodes`)+c.count(`SELECT count(*) FROM contents`) != 0 {
		t.Fatal("rows left behind")
	}
	if _, _, err := c.store.OpenChunk(f.content, 0); err != storage.ErrNotFound {
		t.Fatalf("object left behind: %v", err)
	}
	if n := c.count(`SELECT count(*) FROM events WHERE type IN ('node_deleted', 'trash_emptied')`); n != 2 {
		t.Fatalf("%d events", n)
	}
}

func TestFolderSizes(t *testing.T) {
	c := newCloud(t)
	u, other := c.user("anna"), c.user("bob")
	a, empty := c.folder(u, nil), c.folder(u, nil)
	b := c.folder(u, a)
	c.file(other, c.folder(other, nil), 999)
	wantSizes := func(query string, want map[string]int) {
		t.Helper()
		got := map[string]int{}
		for _, v := range c.want(200, u, "GET", "/nodes/sizes?"+query, nil)["sizes"].([]any) {
			got[v.(obj)["id"].(string)] = int(v.(obj)["size"].(float64))
		}
		if !maps.Equal(got, want) {
			t.Fatalf("%s = %v, want %v", query, got, want)
		}
	}
	c.file(u, nil, 500)
	f := c.file(u, a, testChunk+28, 128)
	nested := c.file(u, b, 228)
	wantSizes("parent=root", map[string]int{a: testChunk + 300, empty: 0})
	wantSizes("parent="+a, map[string]int{b: 200})
	wantSizes("parent="+b, map[string]int{})
	c.want(200, u, "POST", "/nodes/"+f.node+"/copy", copyBody(f, b))
	wantSizes("parent=root", map[string]int{a: 2*testChunk + 400, empty: 0})

	// Both a folder and its parent can be starred.
	for _, id := range []string{a, b} {
		c.want(200, u, "PATCH", "/nodes/"+id, obj{"revision": 1, "starred": true})
	}
	wantSizes("view=starred", map[string]int{a: 2*testChunk + 400, b: testChunk + 300})

	c.want(200, u, "POST", "/nodes/"+nested.node+"/trash", nil)
	wantSizes("parent="+a, map[string]int{b: testChunk + 100})
	wantSizes("view=trash", map[string]int{})
	c.want(200, u, "POST", "/nodes/"+b+"/trash", nil)
	wantSizes("parent=root", map[string]int{a: testChunk + 100, empty: 0})
	wantSizes("view=starred", map[string]int{a: testChunk + 100})
	wantSizes("view=trash", map[string]int{b: testChunk + 300})

	for _, id := range []string{b, f.node, testID()} {
		c.want(404, u, "GET", "/nodes/sizes?parent="+id, nil)
	}
	for _, query := range []string{"", "view=all", "view=trash&parent=root"} {
		c.want(400, u, "GET", "/nodes/sizes?"+query, nil)
	}
}

func TestDeleteInBatches(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	outer := c.folder(u, nil)
	inner := c.folder(u, outer)
	deep := c.folder(u, inner)
	kept := c.folder(u, nil)
	fill := func(parent, prefix string, n int) {
		c.exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?3)
			INSERT INTO contents (id, user_id, encrypted_size, chunk_size, chunk_count, created_at)
			SELECT printf('%s%030d', ?2, n), ?1, 128, 65536, 1, 0 FROM i`, u.id, prefix, n)
		c.exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?3)
			INSERT INTO nodes (id, user_id, parent_id, kind, key_envelope, meta_envelope, content_id, content_key_envelope, manifest_envelope, created_at, updated_at)
			SELECT printf('%s%030d', ?2, n), ?1, ?4, 'file', x'00', x'00', printf('%s%030d', ?2, n), x'00', x'00', 0, 0 FROM i`, u.id, prefix, n, parent)
	}
	fill(outer, "a1", 2500)
	fill(inner, "a2", 1000)
	fill(deep, "a3", 999)
	fill(kept, "a4", 3)
	f := c.file(u, deep)
	copied := copyBody(f, kept)
	c.want(200, u, "POST", "/nodes/"+f.node+"/copy", copied)

	c.want(200, u, "POST", "/nodes/"+outer+"/trash", nil)
	c.want(204, u, "DELETE", "/nodes/"+inner, nil)
	if n := c.count(`SELECT count(*) FROM nodes`); n != 1+2500+1+4 {
		t.Fatalf("%d nodes after deleting the inner folder", n)
	}
	c.want(204, u, "DELETE", "/nodes/"+outer, nil)
	c.want(404, u, "DELETE", "/nodes/"+outer, nil)
	if n, contents := c.count(`SELECT count(*) FROM nodes`), c.count(`SELECT count(*) FROM contents`); n != 5 || contents != 4 {
		t.Fatalf("%d nodes and %d contents left", n, contents)
	}
	if n := c.count(`SELECT count(*) FROM events WHERE detail = ?`, "node "+outer+", 2501 items"); n != 1 {
		t.Fatalf("%d events", n)
	}
	if !c.store.HasObject(f.content) {
		t.Fatal("the copy lost its content")
	}

	// A folder trashed before its parent, single files and more files than one batch holds.
	parent := c.folder(u, nil)
	child := c.folder(u, parent)
	fill(child, "b1", 1500)
	c.want(200, u, "POST", "/nodes/"+child+"/trash", nil)
	c.want(200, u, "POST", "/nodes/"+parent+"/trash", nil)
	fill(kept, "b2", 1200)
	c.exec(`UPDATE nodes SET trashed_at = 1 WHERE id LIKE 'b2%'`)
	c.want(204, u, "POST", "/trash/empty", obj{"before": time.Now().UnixMilli()})
	if n := c.count(`SELECT count(*) FROM nodes`); n != 5 {
		t.Fatalf("%d nodes after emptying the trash", n)
	}
	if n := c.count(`SELECT count(*) FROM released_contents`); n != 0 {
		t.Fatalf("%d contents wait for removal", n)
	}
}

func TestDeleteWhileTreeChanges(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	fill := func(parent, prefix string, n int) {
		c.exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?3)
			INSERT INTO nodes (id, user_id, parent_id, kind, key_envelope, meta_envelope, created_at, updated_at)
			SELECT printf('%s%030d', ?2, n), ?1, ?4, 'folder', x'00', x'00', 0, 0 FROM i`, u.id, prefix, n, parent)
	}
	folder := c.folder(u, nil)
	fill(folder, "a1", 4000)
	c.want(200, u, "POST", "/nodes/"+folder+"/trash", nil)
	replies := make(chan int, 2)
	for range 2 {
		go func() { replies <- c.call(u, "DELETE", "/nodes/"+folder, nil).status }()
	}
	first, second := <-replies, <-replies
	if min(first, second) != 204 || max(first, second) != 204 && max(first, second) != 404 {
		t.Fatalf("two deletions = %d and %d", first, second)
	}
	if n := c.count(`SELECT count(*) FROM nodes`); n != 0 {
		t.Fatalf("%d nodes left", n)
	}

	folder = c.folder(u, nil)
	fill(folder, "b1", 6000)
	c.want(200, u, "POST", "/nodes/"+folder+"/trash", nil)
	go func() { replies <- c.call(u, "DELETE", "/nodes/"+folder, nil).status }()
	for c.count(`SELECT count(*) FROM nodes`) > 6000 {
		time.Sleep(time.Millisecond)
	}
	restored := c.call(u, "POST", "/nodes/"+folder+"/restore", nil).status
	status, left := <-replies, c.count(`SELECT count(*) FROM nodes WHERE trashed_at IS NULL`)
	if restored == 200 && (status != 409 || left < 2) || restored == 404 && (status != 204 || left != 0) {
		t.Fatalf("restore = %d, deletion = %d, %d nodes left", restored, status, left)
	}
}

func TestSharedView(t *testing.T) {
	c := newCloud(t)
	u, other := c.user("anna"), c.user("bob")
	folder := c.folder(u, nil)
	inner, single := c.file(u, folder), c.file(u, nil)
	c.file(u, nil)
	c.wantIDs(u, "view=shared")
	c.want(200, u, "POST", "/shares", obj{"id": testID(), "type": "link", "envelope": symmetric(32), "items": shareItems(folder, inner.node)})
	c.want(200, u, "POST", "/shares", obj{"id": testID(), "type": "link", "envelope": symmetric(32), "items": shareItems(single.node)})
	c.wantIDs(u, "view=shared", folder, single.node)
	c.wantIDs(other, "view=shared")
	c.want(200, u, "POST", "/nodes/"+single.node+"/trash", nil)
	c.wantIDs(u, "view=shared", folder)
}

func TestCopyThenDelete(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	c.exec(`UPDATE users SET quota_bytes = 20000`)
	body := copyBody(f, nil)
	n := c.want(200, u, "POST", "/nodes/"+f.node+"/copy", body)
	if again := c.want(200, u, "POST", "/nodes/"+f.node+"/copy", body); again["created_at"] != n["created_at"] {
		t.Fatal("retry made another copy")
	}
	other := copyBody(f, nil)
	other["id"] = body["id"]
	c.want(409, u, "POST", "/nodes/"+f.node+"/copy", other)
	stale := copyBody(f, nil)
	stale["vault_version"] = 9
	c.want(409, u, "POST", "/nodes/"+f.node+"/copy", stale)
	stale = copyBody(f, nil)
	stale["content_id"] = testID()
	c.want(409, u, "POST", "/nodes/"+f.node+"/copy", stale)
	folder := c.folder(u, nil)
	c.want(400, u, "POST", "/nodes/"+folder+"/copy", copyBody(f, nil))

	twin := f
	twin.node = body["id"].(string)
	c.want(200, u, "POST", "/nodes/"+f.node+"/trash", nil)
	c.want(204, u, "DELETE", "/nodes/"+f.node, nil)
	if r := c.raw(u, "GET", twin.chunk(0), nil, nil); !bytes.Equal(r.body, f.records[0]) {
		t.Fatalf("copy lost its content: %d %s", r.status, r.body)
	}
	c.want(200, u, "POST", "/nodes/"+twin.node+"/trash", nil)
	c.want(204, u, "DELETE", "/nodes/"+twin.node, nil)
	if _, _, err := c.store.OpenChunk(f.content, 0); err != storage.ErrNotFound {
		t.Fatalf("object left behind: %v", err)
	}
}

func TestCrossUserAccess(t *testing.T) {
	c := newCloud(t)
	u, evil := c.user("anna"), c.user("eve")
	folder := c.folder(u, nil)
	f := c.file(u, folder)
	up := newTestFile(testID(), 100)
	c.want(200, u, "POST", "/uploads", up.body(nil))
	share := testID()
	c.want(200, u, "POST", "/shares", obj{"id": share, "type": "link", "envelope": symmetric(32), "items": shareItems(f.node)})
	for _, tc := range []struct {
		method, path string
		body         obj
	}{
		{"GET", "/nodes/" + f.node, nil},
		{"GET", "/nodes?parent=" + folder, nil},
		{"GET", "/nodes/sizes?parent=" + folder, nil},
		{"GET", f.chunk(0), nil},
		{"PATCH", "/nodes/" + f.node, obj{"revision": 1, "starred": true}},
		{"POST", "/nodes/" + f.node + "/copy", copyBody(f, nil)},
		{"POST", "/nodes/" + f.node + "/trash", nil},
		{"POST", "/nodes/" + f.node + "/restore", nil},
		{"DELETE", "/nodes/" + f.node, nil},
		{"POST", "/uploads", newTestFile(f.node, 100).body(nil)},
		{"POST", "/uploads", newTestFile(testID(), 100).body(folder)},
		{"GET", "/uploads/" + up.content, nil},
		{"POST", "/uploads/" + up.content + "/commit", up.commit(nil)},
		{"POST", "/uploads/" + f.content + "/commit", f.commit(nil)},
		{"DELETE", "/uploads/" + up.content, nil},
		{"POST", "/shares", obj{"id": testID(), "type": "link", "envelope": symmetric(32), "items": shareItems(f.node)}},
		{"DELETE", "/shares/" + share, nil},
		{"GET", "/shares/" + share, nil},
		{"GET", "/shares/" + share + "/nodes/" + f.node + "/chunks/0?content=" + f.content, nil},
	} {
		c.want(404, evil, tc.method, tc.path, tc.body)
	}
	if r := c.put(evil, up.content, 0, up.records[0]); r.status != 404 {
		t.Fatalf("foreign chunk = %d", r.status)
	}
	c.want(409, evil, "POST", "/uploads", up.body(nil))
	for path, list := range map[string]string{"/nodes?view=all": "nodes", "/uploads": "uploads", "/shares": "shares", "/shares/incoming": "shares"} {
		if got := c.want(200, evil, "GET", path, nil)[list].([]any); len(got) != 0 {
			t.Fatalf("%s leaks %v", path, got)
		}
	}
}

func TestExternalScopes(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	folder := c.folder(u, nil)
	f := c.file(u, nil)
	up := newTestFile(testID(), 100)
	link := func() obj {
		return obj{"id": testID(), "type": "link", "envelope": symmetric(32), "items": shareItems(f.node)}
	}
	for _, tc := range []struct {
		scope        identity.Scope
		method, path string
		body         obj
		status       int
	}{
		{identity.FilesRead, "GET", "/nodes?view=all", nil, 200},
		{identity.FilesRead, "GET", "/nodes/" + f.node, nil, 200},
		{identity.FilesRead, "GET", "/nodes/sizes?parent=root", nil, 200},
		{identity.FilesRead, "GET", f.chunk(0), nil, 200},
		{identity.FilesWrite, "PATCH", "/nodes/" + f.node, obj{"revision": 1, "starred": true}, 200},
		{identity.FoldersWrite, "PATCH", "/nodes/" + folder, obj{"revision": 1, "starred": true}, 200},
		{identity.FilesWrite, "POST", "/nodes/" + f.node + "/copy", copyBody(f, nil), 200},
		{identity.FoldersWrite, "POST", "/nodes/" + folder + "/copy", copyBody(f, nil), 400},
		{identity.FoldersWrite, "POST", "/nodes", folderBody(testID(), nil), 200},
		{identity.FilesWrite, "POST", "/uploads", up.body(nil), 200},
		{identity.FilesWrite, "GET", "/uploads", nil, 200},
		{identity.FilesWrite, "GET", "/uploads/" + up.content, nil, 200},
		{identity.FilesWrite, "PUT", "/uploads/" + up.content + "/chunks/0", nil, 400},
		{identity.FilesWrite, "POST", "/uploads/" + up.content + "/commit", up.commit(nil), 409},
		{identity.FilesWrite, "DELETE", "/uploads/" + up.content, nil, 204},
		{identity.SharesWrite, "POST", "/shares", link(), 200},
		{identity.SharesWrite, "DELETE", "/shares/" + testID(), nil, 404},
		{identity.SharesWrite, "GET", "/users/lookup?username=anna", nil, 200},
		{identity.SharesRead, "GET", "/shares", nil, 200},
		{identity.SharesRead, "GET", "/shares/incoming", nil, 200},
		{identity.SharesRead, "GET", "/shares/" + testID(), nil, 404},
		{identity.SharesRead, "GET", "/shares/" + testID() + "/nodes/" + f.node + "/chunks/0", nil, 404},
		{identity.FilesDelete, "POST", "/nodes/" + folder + "/trash", nil, 200},
		{identity.FilesDelete, "POST", "/nodes/" + folder + "/restore", nil, 200},
		{identity.FilesDelete, "DELETE", "/nodes/" + folder, nil, 409},
	} {
		others := slices.DeleteFunc(slices.Clone(identity.AllScopes), func(s identity.Scope) bool { return s == tc.scope })
		if r := c.call(u.with(others...), tc.method, tc.path, tc.body); r.status != 403 || r.code() != "insufficient_scope" {
			t.Errorf("%s %s without %s = %d %s", tc.method, tc.path, tc.scope, r.status, r.body)
		}
		if r := c.call(u.with(tc.scope), tc.method, tc.path, tc.body); r.status != tc.status {
			t.Errorf("%s %s with %s = %d %s", tc.method, tc.path, tc.scope, r.status, r.body)
		}
	}
	all := u.with(identity.AllScopes...)
	c.want(404, all, "POST", "/trash/empty", nil)
	c.want(404, all, "GET", "/public/shares/"+testID(), nil)
}
