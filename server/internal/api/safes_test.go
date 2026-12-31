package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/instance"
	"pavilion/server/internal/safes"
	"pavilion/server/internal/storage"
)

const blockUsage = files.BlockSize + files.ContentOverhead

func safeBody(id string) obj {
	return obj{"id": id, "vault_version": 1, "header": symmetric(2048), "index_envelope": symmetric(65536)}
}

func (p *person) safe() string {
	p.s.t.Helper()
	id := testID()
	p.want(200, "POST", "/safes", safeBody(id))
	return id
}

func newBlock() []byte {
	b := make([]byte, files.BlockSize)
	rand.Read(b)
	return b
}

func (p *person) blockRequest(safe, id string, body io.Reader, length int64, sum [32]byte) *http.Request {
	r := p.request("PUT", "/safes/"+safe+"/blocks/"+id, nil)
	r.Body, r.ContentLength = io.NopCloser(body), length
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
	return r
}

func (p *person) putBlock(safe, id string, block []byte) (int, string) {
	return p.send(p.blockRequest(safe, id, bytes.NewReader(block), int64(len(block)), sha256.Sum256(block)))
}

func (p *person) block(safe string) string {
	p.s.t.Helper()
	id := testID()
	if code, text := p.putBlock(safe, id, newBlock()); code != 204 {
		p.s.t.Fatalf("block = %d %s", code, text)
	}
	return id
}

func indexBody(revision int, add, remove []string) obj {
	return obj{"revision": revision, "index_envelope": symmetric(65536), "add": add, "remove": remove}
}

func (p *person) used() int64 {
	return p.s.number(`SELECT used_bytes FROM users WHERE id = ?`, p.id)
}

func (s *site) safes() *safes.Service {
	return safes.NewService(s.db, s.store, slog.New(slog.DiscardHandler))
}

func (s *site) checkCounters() {
	s.t.Helper()
	counts, err := files.Recount(s.t.Context(), s.db.Read())
	if err != nil {
		s.t.Fatal(err)
	}
	for _, c := range counts {
		if !c.Correct() {
			s.t.Fatalf("counters differ: %+v", c)
		}
	}
}

func TestSafeLifecycle(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	empty := p.used()
	id, body := testID(), obj(nil)
	body = safeBody(id)
	p.want(200, "POST", "/safes", body)
	p.want(200, "POST", "/safes", body)
	p.wantCode("conflict", "POST", "/safes", safeBody(id))
	list := p.want(200, "GET", "/safes", nil)["safes"].([]any)
	if len(list) != 1 || list[0].(obj)["header"] != body["header"] || list[0].(obj)["index_envelope"] != nil {
		t.Fatalf("list = %v", list)
	}
	if f := p.want(200, "GET", "/safes/"+id, nil); f["index_envelope"] != body["index_envelope"] || f["revision"] != 1.0 {
		t.Fatal("wrong index")
	}

	kept, removed, records := testID(), testID(), [][]byte{newBlock(), newBlock()}
	for i, block := range []string{kept, removed} {
		if code, text := p.putBlock(id, block, records[i]); code != 204 {
			t.Fatalf("block = %d %s", code, text)
		}
	}
	if code, _ := p.putBlock(id, kept, records[0]); code != 204 {
		t.Errorf("repeated block = %d", code)
	}
	if code, _ := p.putBlock(id, kept, records[1]); code != 409 {
		t.Errorf("another block with a used ID = %d", code)
	}
	change := indexBody(1, []string{kept, removed}, nil)
	for range 2 {
		if r := p.want(200, "PUT", "/safes/"+id+"/index", change); r["revision"] != 2.0 {
			t.Fatalf("revision = %v", r)
		}
	}
	if code, text := p.send(p.request("GET", "/safes/"+id+"/blocks/"+kept, nil)); code != 200 || text != string(records[0]) {
		t.Fatalf("download = %d", code)
	}
	s.checkCounters()

	p.want(200, "PUT", "/safes/"+id+"/index", indexBody(2, nil, []string{removed}))
	if code, _ := p.send(p.request("GET", "/safes/"+id+"/blocks/"+removed, nil)); code != 404 {
		t.Errorf("removed block = %d", code)
	}
	if s.store.HasObject(removed) || !s.store.HasObject(kept) {
		t.Fatal("wrong objects on disk")
	}
	if want := empty + 1024 + 2078 + 65566 + blockUsage; p.used() != want {
		t.Errorf("used %d, want %d", p.used(), want)
	}

	p.wantCode("forbidden", "POST", "/safes/"+id+"/delete", obj{"current_auth_key": random32()})
	p.want(204, "POST", "/safes/"+id+"/delete", obj{"current_auth_key": p.authKey})
	p.wantCode("not_found", "GET", "/safes/"+id, nil)
	if s.store.HasObject(kept) || p.used() != empty || s.number(`SELECT count(*) FROM safes`)+s.number(`SELECT count(*) FROM safe_blocks`) != 0 {
		t.Fatal("a deleted safe left something")
	}
	s.checkCounters()
}

func TestSafeIndexConflicts(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id, other := p.safe(), p.safe()
	block, foreign := p.block(id), p.block(other)
	path := "/safes/" + id + "/index"
	p.want(200, "PUT", path, indexBody(1, []string{block}, nil))
	for name, body := range map[string]obj{
		"old revision":   indexBody(1, nil, nil),
		"next revision":  indexBody(3, nil, nil),
		"unknown block":  indexBody(2, []string{testID()}, nil),
		"another safe":   indexBody(2, []string{foreign}, nil),
		"already in use": indexBody(2, []string{block}, nil),
	} {
		if code, text := p.send(p.request("PUT", path, body)); code != 409 {
			t.Errorf("%s = %d %s", name, code, text)
		}
	}
	// Blocks of another safe cannot be removed here; discarding spares what the index refers to.
	p.want(200, "PUT", path, indexBody(2, nil, []string{foreign}))
	p.want(204, "POST", "/safes/"+id+"/discard", obj{"blocks": []string{block, foreign}})
	if !s.store.HasObject(block) || !s.store.HasObject(foreign) {
		t.Fatal("a block was lost")
	}
	p.want(204, "POST", "/safes/"+other+"/discard", obj{"blocks": []string{foreign}})
	if s.store.HasObject(foreign) {
		t.Fatal("a discarded block is still there")
	}

	header := p.want(200, "GET", "/safes/"+id, nil)["header"]
	next := symmetric(2048)
	p.want(204, "PUT", "/safes/"+id+"/header", obj{"previous": header, "header": next})
	p.want(204, "PUT", "/safes/"+id+"/header", obj{"previous": header, "header": next})
	p.wantCode("conflict", "PUT", "/safes/"+id+"/header", obj{"previous": header, "header": symmetric(2048)})
	s.checkCounters()
}

func TestSafeValidation(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	for name, change := range map[string]obj{
		"id": {"id": "x"}, "short header": {"header": symmetric(2047)}, "no index": {"index_envelope": ""}, "field": {"name": "secret"},
	} {
		body := safeBody(testID())
		for k, v := range change {
			body[k] = v
		}
		if code, _ := p.send(p.request("POST", "/safes", body)); code != 400 {
			t.Errorf("%s = %d", name, code)
		}
	}
	stale := safeBody(testID())
	stale["vault_version"] = 2
	p.wantCode("conflict", "POST", "/safes", stale)

	before, block := p.used(), newBlock()
	sum := sha256.Sum256(block)
	long := append(bytes.Clone(block), 0)
	for name, r := range map[string]*http.Request{
		"announced size": p.blockRequest(id, testID(), bytes.NewReader(block[:5]), 5, sum),
		"short":          p.blockRequest(id, testID(), bytes.NewReader(block[:5]), -1, sum),
		"long":           p.blockRequest(id, testID(), bytes.NewReader(long), -1, sum),
		"checksum":       p.blockRequest(id, testID(), bytes.NewReader(block), files.BlockSize, sha256.Sum256(nil)),
		"broken":         p.blockRequest(id, testID(), io.MultiReader(bytes.NewReader(block[:5]), readerFunc(func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF })), files.BlockSize, sum),
		"block ID":       p.blockRequest(id, "x", bytes.NewReader(block), files.BlockSize, sum),
	} {
		if code, text := p.send(r); code != 400 {
			t.Errorf("%s = %d %s", name, code, text)
		}
	}
	if p.used() != before || s.number(`SELECT count(*) FROM safe_blocks`) != 0 {
		t.Error("a refused block kept its reservation")
	}
	if e, _ := os.ReadDir(filepath.Join(s.dir, "uploads", ".tmp")); len(e) != 0 {
		t.Errorf("%d temporary files left", len(e))
	}
	for range 19 {
		p.safe()
	}
	p.wantCode("bad_request", "POST", "/safes", safeBody(testID()))
}

func TestSafeIndexSize(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	path := "/safes/" + id + "/index"
	body := indexBody(1, nil, nil)
	body["index_envelope"] = symmetric(16 << 20)
	p.want(200, "PUT", path, body)
	if got := p.want(200, "GET", "/safes/"+id, nil)["index_envelope"]; got != body["index_envelope"] {
		t.Error("a large index was not returned")
	}
	body = indexBody(2, nil, nil)
	body["index_envelope"] = symmetric(16<<20 + 1)
	p.wantCode("bad_request", "PUT", path, body)
	r := p.request("PUT", path, nil)
	r.Body, r.ContentLength = io.NopCloser(readerFunc(func([]byte) (int, error) {
		t.Error("an oversized body was read")
		return 0, io.EOF
	})), safeBodyLimit+1
	if code, _ := p.send(r); code != 413 {
		t.Errorf("announced size = %d", code)
	}
	r = p.request("PUT", path, body)
	r.ContentLength = -1
	if code, _ := p.send(r); code != 413 {
		t.Errorf("unknown size = %d", code)
	}
	s.checkCounters()
}

func TestSafeMemoryIsBounded(t *testing.T) {
	h := safeHandlers{slots: files.NewSlots(1), small: files.NewSlots(1), memory: &memoryBudget{}}
	hold := func(user string, n int64) (func(), error) {
		return h.hold(t.Context(), httptest.NewRecorder(), user, n)
	}
	var releases []func()
	for i := range int64(safeMemory / (safeCopies * safeBodyLimit)) {
		release, err := hold(hexID(int(i)), safeBodyLimit)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	if _, err := hold(hexID(0), 2<<20); err == nil {
		t.Error("one user handles two large indexes at once")
	}
	if _, err := hold(hexID(99), safeBodyLimit); err == nil {
		t.Error("the total is not bounded")
	}
	if _, err := hold(hexID(99), DefaultBodyLimit); err != nil {
		t.Error("small indexes have to wait")
	}
	for _, release := range releases {
		release()
	}
	if _, err := hold(hexID(99), safeBodyLimit); err != nil {
		t.Error("memory was not released")
	}
}

func TestStalledSafeIndexIsCutOff(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	body := indexBody(1, nil, nil)
	body["index_envelope"] = symmetric(2 << 20)
	r := p.request("PUT", "/safes/"+p.safe()+"/index", body)
	w, sent, start := &deadlineRecorder{ResponseWriter: httptest.NewRecorder()}, r.Body, time.Now()
	var first time.Duration
	r.Body = io.NopCloser(readerFunc(func(b []byte) (int, error) {
		if first == 0 {
			first = w.read.Sub(start)
		}
		return sent.Read(b)
	}))
	s.handler.ServeHTTP(w, r)
	if first < rotationGrace || first > rotationGrace+5*time.Second {
		t.Errorf("a sender may stall for %s", first)
	}
	if n := s.number(`SELECT revision FROM safes`); n != 2 {
		t.Errorf("the index was not saved, revision %d", n)
	}
}

func TestSafeQuota(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	s.exec(`UPDATE users SET quota_bytes = used_bytes + ?`, 3*blockUsage)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	block := newBlock()
	sum := sha256.Sum256(block)
	for range 8 {
		r := p.blockRequest(id, testID(), bytes.NewReader(block), files.BlockSize, sum)
		wg.Go(func() {
			w := httptest.NewRecorder()
			s.handler.ServeHTTP(w, r)
			if w.Code == 204 {
				accepted.Add(1)
			} else if !strings.Contains(w.Body.String(), "quota_exceeded") {
				t.Errorf("%d %s", w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 3 {
		t.Errorf("%d blocks accepted", accepted.Load())
	}
	p.wantCode("quota_exceeded", "POST", "/safes", safeBody(testID()))
	larger := indexBody(1, nil, nil)
	larger["index_envelope"] = symmetric(131072)
	p.wantCode("quota_exceeded", "PUT", "/safes/"+id+"/index", larger)
	p.want(200, "PUT", "/safes/"+id+"/index", indexBody(1, nil, nil))
	s.checkCounters()
}

func TestParallelBlocksAreLimited(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id, block := p.safe(), newBlock()
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan int)
	const limit = 8
	for range limit {
		body := &stalledBody{Reader: bytes.NewReader(nil), started: make(chan struct{}), release: release}
		r := p.blockRequest(id, testID(), io.MultiReader(bytes.NewReader(block[:50]), body), files.BlockSize, sha256.Sum256(block))
		go func() { <-body.started; started <- struct{}{} }()
		go func() {
			w := httptest.NewRecorder()
			s.handler.ServeHTTP(w, r)
			done <- w.Code
		}()
	}
	for range limit {
		<-started
	}
	if code, _ := p.putBlock(id, testID(), block); code != 429 {
		t.Errorf("ninth block = %d", code)
	}
	close(release)
	for range limit {
		if code := <-done; code != 400 {
			t.Errorf("aborted block = %d", code)
		}
	}
	p.block(id)
}

func TestSafesArePrivate(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	m := s.member("mallory")
	id := p.safe()
	block := p.block(id)
	p.want(200, "PUT", "/safes/"+id+"/index", indexBody(1, []string{block}, nil))
	own := m.safe()
	path := "/safes/" + id
	header := p.want(200, "GET", path, nil)["header"]
	for route, body := range map[string]obj{
		"GET " + path: nil, "GET " + path + "/blocks/" + block: nil, "GET /safes/" + own + "/blocks/" + block: nil,
		"PUT " + path + "/header": {"previous": header, "header": symmetric(2048)}, "PUT " + path + "/index": indexBody(2, nil, []string{block}),
		"POST " + path + "/discard": {"blocks": []string{block}}, "POST " + path + "/delete": {"current_auth_key": m.authKey},
	} {
		method, path, _ := strings.Cut(route, " ")
		if code, text := m.send(m.request(method, path, body)); code != 404 {
			t.Errorf("%s = %d %s", route, code, text)
		}
	}
	if code, _ := m.putBlock(id, testID(), newBlock()); code != 404 {
		t.Errorf("block in a foreign safe = %d", code)
	}
	if code, _ := m.putBlock(own, block, newBlock()); code != 409 {
		t.Errorf("block with a foreign ID = %d", code)
	}
	m.want(200, "PUT", "/safes/"+own+"/index", indexBody(1, nil, []string{block}))
	if n := len(m.want(200, "GET", "/safes", nil)["safes"].([]any)); n != 1 || !s.store.HasObject(block) {
		t.Fatalf("%d safes listed", n)
	}

	// Neither the ID of a safe nor that of a block means anything outside of its own routes.
	for _, target := range []string{id, block} {
		p.wantCode("not_found", "GET", "/nodes/"+target, nil)
		p.wantCode("not_found", "GET", "/nodes?parent="+target, nil)
		p.wantCode("not_found", "POST", "/nodes/"+target+"/trash", nil)
		p.wantCode("not_found", "POST", "/shares", obj{"id": testID(), "type": "link", "envelope": symmetric(32), "items": shareItems(target)})
		p.wantCode("conflict", "POST", "/uploads", obj{"content_id": block, "node_id": testID(), "parent_id": nil,
			"chunk_size": testChunk, "chunk_count": 1, "encrypted_size": 100})
	}
	for _, view := range []string{"all", "recent", "starred", "trash", "shared"} {
		if n := len(p.want(200, "GET", "/nodes?view="+view, nil)["nodes"].([]any)); n != 0 {
			t.Errorf("%s lists %d nodes", view, n)
		}
	}
	if n := len(p.want(200, "GET", "/nodes/sizes?parent=root", nil)["sizes"].([]any)); n != 0 {
		t.Errorf("%d folder sizes", n)
	}
	guest := s.browser()
	guest.wantCode("unauthorized", "GET", "/safes", nil)
	p.elsewhere().wantCode("device_required", "GET", "/safes", nil)
}

func TestTokensCannotReachSafes(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	if _, err := s.settings.Update(t.Context(), func(v *admin.Settings) error { v.ExternalAPIEnabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	secret := p.want(200, "POST", "/tokens", obj{"name": "cli", "scopes": identity.AllScopes})["secret"].(string)
	call := func(prefix, path string) (int, string) {
		r := httptest.NewRequest("GET", "https://cloud.example"+prefix+path, nil)
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, text := call(ExternalPrefix, "/me"); code != 200 {
		t.Fatalf("the token does not work: %d %s", code, text)
	}
	for _, path := range []string{"/safes", "/safes/" + id} {
		if code, text := call(ExternalPrefix, path); code != 404 {
			t.Errorf("external %s = %d %s", path, code, text)
		}
		if code, text := call(InternalPrefix, path); code != 401 {
			t.Errorf("internal %s = %d %s", path, code, text)
		}
	}
}

func TestSafeBlocksExpire(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	used, fresh, late := p.block(id), p.block(id), p.block(id)
	p.want(200, "PUT", "/safes/"+id+"/index", indexBody(1, []string{used}, nil))
	before := p.used()
	s.exec(`UPDATE safe_blocks SET expires_at = 1 WHERE id = ?`, late)
	if err := s.safes().Purge(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.store.HasObject(late) || !s.store.HasObject(used) || !s.store.HasObject(fresh) || p.used() != before-blockUsage {
		t.Fatal("wrong blocks expired")
	}
	// Continuing an upload keeps its earlier blocks.
	s.exec(`UPDATE safe_blocks SET expires_at = unixepoch() * 1000 + 60000 WHERE id = ?`, fresh)
	p.block(id)
	if s.number(`SELECT count(*) FROM safe_blocks WHERE expires_at < (unixepoch() + 3600) * 1000`) != 0 {
		t.Error("an active upload would expire")
	}
	s.checkCounters()
}

func TestInterruptedSafeWork(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id, block := p.safe(), newBlock()
	reserve := func(target string) {
		s.exec(`INSERT INTO safe_blocks (id, safe_id, user_id, expires_at) VALUES (?, ?, ?, unixepoch() * 1000 + 80000000)`, target, id, p.id)
	}
	object := func(target string) {
		if err := errors.Join(s.store.Begin(target), os.WriteFile(filepath.Join(s.dir, "uploads", target, "0"), newBlock(), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	// The first stopped before and the second after the object was complete.
	begun, moved := testID(), testID()
	reserve(begun)
	object(begun)
	reserve(moved)
	object(moved)
	if err := s.store.Commit(moved, []int64{files.BlockSize}); err != nil {
		t.Fatal(err)
	}
	p.wantCode("conflict", "PUT", "/safes/"+id+"/index", indexBody(1, []string{moved}, nil))
	for _, target := range []string{begun, moved} {
		if code, text := p.putBlock(id, target, block); code != 204 {
			t.Fatalf("retry = %d %s", code, text)
		}
		if code, text := p.send(p.request("GET", "/safes/"+id+"/blocks/"+target, nil)); code != 200 || text != string(block) {
			t.Errorf("download = %d", code)
		}
	}
	p.want(200, "PUT", "/safes/"+id+"/index", indexBody(1, []string{begun, moved}, nil))

	s.exec(`UPDATE safes SET deleted = 1 WHERE id = ?`, id)
	p.wantCode("not_found", "GET", "/safes/"+id, nil)
	if err := s.safes().Purge(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.number(`SELECT count(*) FROM safes`) != 0 || s.store.HasObject(begun) || s.store.HasObject(moved) {
		t.Fatal("the deletion was not finished")
	}
	s.checkCounters()
}

func TestSafeDeletedDuringUpload(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id, target, block := p.safe(), testID(), newBlock()
	body := &stalledBody{Reader: bytes.NewReader(block[50:]), started: make(chan struct{}), release: make(chan struct{})}
	r := p.blockRequest(id, target, io.MultiReader(bytes.NewReader(block[:50]), body), files.BlockSize, sha256.Sum256(block))
	done := make(chan int)
	go func() {
		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)
		done <- w.Code
	}()
	<-body.started
	p.want(204, "POST", "/safes/"+id+"/delete", obj{"current_auth_key": p.authKey})
	close(body.release)
	if code := <-done; code != 404 {
		t.Errorf("late block = %d", code)
	}
	if s.store.HasObject(target) || s.number(`SELECT count(*) FROM safe_blocks`)+s.number(`SELECT count(*) FROM released_contents`) != 0 {
		t.Fatal("the late block stayed")
	}
	s.checkCounters()
}

func TestCheckKnowsSafeBlocks(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	block, lost := p.block(id), p.block(id)
	check := func() instance.Report {
		r, err := instance.Check(context.Background(), filepath.Join(s.dir, "p.db"), s.store)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := check(); r.Contents != 2 || len(r.Unreferenced)+len(r.Missing)+len(r.Damaged)+len(r.Miscounted) != 0 {
		t.Fatalf("report = %+v", r)
	}
	if n, err := instance.DeleteUnreferenced(t.Context(), filepath.Join(s.dir, "p.db"), s.store, []string{block}); err != nil || n != 0 {
		t.Fatalf("%d blocks deleted: %v", n, err)
	}
	if err := s.store.Delete(lost); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(s.dir, "objects", block[:2], block[2:4], block, "0"), 5); err != nil {
		t.Fatal(err)
	}
	if r := check(); len(r.Missing) != 1 || r.Missing[0].ContentID != lost || len(r.Damaged) != 1 || r.Damaged[0].ContentID != block {
		t.Fatalf("report = %+v", r)
	}
}

func TestRotationKeepsSafes(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	m := s.member("mallory")
	a, b, foreign := p.safe(), p.safe(), m.safe()
	keys := p.want(200, "GET", "/vault/keys", nil)
	if n := len(keys["safes"].([]any)); n != 2 {
		t.Fatalf("%d headers", n)
	}
	hashOf := func(owner *person, id string) string {
		header, err := base64.RawURLEncoding.DecodeString(owner.want(200, "GET", "/safes/"+id, nil)["header"].(string))
		if err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256(header)
		return base64.RawURLEncoding.EncodeToString(hash[:])
	}
	hashes := map[string]string{a: hashOf(p, a), b: hashOf(p, b), foreign: hashOf(m, foreign)}
	header := func(id string) obj {
		return obj{"id": id, "previous_sha256": hashes[id], "header": symmetric(2048)}
	}
	rotation := func(safes ...obj) obj {
		body := p.rotation(1)
		body["safes"] = safes
		return body
	}
	for name, body := range map[string]obj{
		"none": p.rotation(1), "missing": rotation(header(a)), "twice": rotation(header(a), header(a)),
		"foreign": rotation(header(a), header(foreign)), "extra": rotation(header(a), header(b), header(foreign)),
	} {
		if code, text := p.send(p.request("POST", "/vault/rotate", body)); code != 409 {
			t.Errorf("%s = %d %s", name, code, text)
		}
	}
	p.wantCode("bad_request", "POST", "/vault/rotate", rotation(obj{"id": a, "previous_sha256": hashes[a], "header": symmetric(5)}, header(b)))
	p.wantCode("bad_request", "POST", "/vault/rotate", rotation(obj{"id": a, "header": symmetric(2048)}, header(b)))

	// A new password that is set while the rotation is prepared must stay.
	outdated := rotation(header(a), header(b))
	changed := symmetric(2048)
	previous := p.want(200, "GET", "/safes/"+a, nil)["header"]
	p.want(204, "PUT", "/safes/"+a+"/header", obj{"previous": previous, "header": changed})
	p.wantCode("conflict", "POST", "/vault/rotate", outdated)
	if got := p.want(200, "GET", "/safes/"+a, nil)["header"]; got != changed {
		t.Fatal("a rotation brought an old header back")
	}
	hashes[a] = hashOf(p, a)

	next := []obj{header(a), header(b)}
	p.want(204, "POST", "/vault/rotate", rotation(next...))
	for _, h := range next {
		if got := p.want(200, "GET", "/safes/"+h["id"].(string), nil)["header"]; got != h["header"] {
			t.Error("a header was not replaced")
		}
	}
	p.wantCode("conflict", "POST", "/safes", safeBody(testID()))
	s.checkCounters()
}

func TestSafesLeaveNoTraces(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	block := p.block(id)
	p.want(200, "PUT", "/safes/"+id+"/index", indexBody(1, []string{block}, nil))
	p.send(p.request("GET", "/safes/"+id+"/unknown/"+block, nil))
	s.browser().send(s.browser().request("GET", "/safes/"+id+"/blocks/"+block, nil))
	s.handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "https://cloud.example/vault/"+id, nil))
	p.want(204, "POST", "/safes/"+id+"/delete", obj{"current_auth_key": p.authKey})
	logs := s.logs.String()
	if strings.Contains(logs, id) || strings.Contains(logs, block) || !strings.Contains(logs, "/safes/{id}/blocks/{block}") {
		t.Errorf("logs = %s", logs)
	}
	if s.number(`SELECT count(*) FROM events WHERE type LIKE 'safe_%'`) != 2 || s.number(`SELECT count(*) FROM events WHERE type LIKE 'safe_%' AND detail <> ''`) != 0 {
		t.Error("events tell more than that a safe was created and deleted")
	}
}

func TestDeleteExact(t *testing.T) {
	c := newCloud(t)
	u, other := c.user("anna"), c.user("bob")
	outer := c.folder(u, nil)
	inner := c.folder(u, outer)
	moved, changed, trashed, foreign := c.file(u, inner), c.file(u, inner), c.file(u, outer), c.file(other, nil)
	c.want(200, u, "PATCH", "/nodes/"+changed.node, obj{"revision": 1, "starred": true})
	c.want(200, u, "POST", "/nodes/"+trashed.node+"/trash", nil)
	remove := func(want int, ids ...string) {
		t.Helper()
		var nodes []obj
		for _, id := range ids {
			nodes = append(nodes, obj{"id": id, "revision": 1})
		}
		if got := c.want(200, u, "POST", "/nodes/delete-exact", obj{"nodes": nodes})["deleted"].([]any); len(got) != want {
			t.Fatalf("deleted %v, want %d", got, want)
		}
	}
	remove(1, moved.node, changed.node, trashed.node, inner, outer)
	// Repeating a request whose answer was lost reports the same.
	remove(1, moved.node, changed.node, trashed.node, inner, outer)
	// Nodes of others look like nodes that do not exist.
	remove(2, foreign.node, testID())
	if c.store.HasObject(moved.content) || !c.store.HasObject(changed.content) || !c.store.HasObject(trashed.content) || !c.store.HasObject(foreign.content) {
		t.Fatal("wrong contents deleted")
	}
	c.want(204, u, "DELETE", "/nodes/"+trashed.node, nil)
	c.want(200, u, "PATCH", "/nodes/"+changed.node, obj{"revision": 2, "parent_id": nil})
	remove(2, inner, outer)
	folder := c.folder(u, nil)
	inside := c.file(u, folder)
	c.want(200, u, "POST", "/nodes/"+folder+"/trash", nil)
	remove(0, inside.node, folder)
	if r := c.call(u.with(identity.AllScopes...), "POST", "/nodes/delete-exact", obj{"nodes": []obj{}}); r.status < 400 {
		t.Errorf("token = %d", r.status)
	}
}

func TestSafesSurviveBackup(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	id := p.safe()
	block := p.block(id)
	p.want(200, "PUT", "/safes/"+id+"/index", indexBody(1, []string{block}, nil))
	b, err := s.db.Backup(t.Context(), t.TempDir(), database.KindManual)
	if err != nil || b.Size == 0 {
		t.Fatal(err)
	}
	if err := errors.Join(s.safes().Purge(t.Context()), files.PurgeReleased(t.Context(), s.db, s.store, slog.New(slog.DiscardHandler))); err != nil {
		t.Fatal(err)
	}
	if !s.store.HasObject(block) {
		t.Fatal("a job deleted a block in use")
	}
	if _, _, err := s.store.OpenChunk(block, 0); errors.Is(err, storage.ErrNotFound) {
		t.Fatal(err)
	}
}
