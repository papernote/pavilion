package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/storage"
	"pavilion/server/internal/uploads"
)

const fullRecord = testChunk + 28

func (c *cloud) service() *uploads.Service {
	return uploads.NewService(c.db, c.store, c.settings, c.log)
}

func (c *cloud) setting(change func(*admin.Settings)) {
	c.t.Helper()
	if _, err := c.settings.Update(context.Background(), func(s *admin.Settings) error { change(s); return nil }); err != nil {
		c.t.Fatal(err)
	}
}

func TestUploadLifecycle(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := newTestFile(testID(), fullRecord, fullRecord, 29)
	first := c.want(200, u, "POST", "/uploads", f.body(nil))
	if got := first["received"].([]any); len(got) != 0 {
		t.Fatalf("received = %v", got)
	}
	c.want(200, u, "POST", "/uploads", f.body(nil))
	other := f.body(nil)
	other["node_id"] = testID()
	c.want(409, u, "POST", "/uploads", other)

	c.exec(`UPDATE uploads SET expires_at = ?`, time.Now().Add(time.Hour).UnixMilli())
	for _, i := range []int{2, 0, 0} {
		if r := c.put(u, f.content, i, f.records[i]); r.status != 204 {
			t.Fatalf("chunk %d = %d %s", i, r.status, r.body)
		}
	}
	state := c.want(200, u, "GET", "/uploads/"+f.content, nil)
	if got := state["received"].([]any); len(got) != 2 || got[0] != 0.0 || got[1] != 2.0 {
		t.Fatalf("received = %v", got)
	}
	if left := int64(state["expires_at"].(float64)) - time.Now().UnixMilli(); left < (uploads.Lifetime - time.Hour).Milliseconds() {
		t.Fatal("activity did not extend the upload")
	}
	commit := f.commit(nil)
	c.want(409, u, "POST", "/uploads/"+f.content+"/commit", commit)
	replaced := newTestFile("", fullRecord).records[0]
	if r := c.put(u, f.content, 1, replaced); r.status != 204 {
		t.Fatal(r.status)
	}
	c.want(409, u, "POST", "/uploads/"+f.content+"/commit", commit)
	if r := c.put(u, f.content, 1, f.records[1]); r.status != 204 {
		t.Fatal(r.status)
	}
	n := c.want(200, u, "POST", "/uploads/"+f.content+"/commit", commit)
	if n["revision"] != 1.0 || n["content"].(obj)["encrypted_size"] != float64(f.size) {
		t.Fatalf("node = %v", n)
	}
	if again := c.want(200, u, "POST", "/uploads/"+f.content+"/commit", commit); again["id"] != f.node {
		t.Fatalf("repeated commit = %v", again)
	}
	c.want(409, u, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
	c.want(409, u, "POST", "/uploads", f.body(nil))
	c.want(404, u, "GET", "/uploads/"+f.content, nil)
	for i, rec := range f.records {
		if r := c.raw(u, "GET", f.chunk(i), nil, nil); r.status != 200 || !bytes.Equal(r.body, rec) {
			t.Fatalf("chunk %d = %d", i, r.status)
		}
	}
	c.want(404, u, "GET", f.chunk(3), nil)
	c.want(404, u, "GET", f.chunk(-1), nil)
}

func TestEmptyFile(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := newTestFile(testID())
	c.send(u, f, nil)
	c.want(200, u, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
	c.want(404, u, "GET", f.chunk(0), nil)
}

func TestUploadValidation(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	for _, tc := range []struct{ chunk, count, size int64 }{
		{testChunk, 0, 1}, {testChunk, 1, 0}, {testChunk, 1, 28}, {testChunk, 1, fullRecord + 1},
		{testChunk, 2, fullRecord + 28}, {testChunk, 2, 2*fullRecord + 1}, {testChunk, -1, 0},
		{testChunk + 1, 1, 100}, {testChunk / 2, 1, 100}, {1 << 25, 1, 100}, {0, 0, 0}, {-1 << 63, 1, 100},
		{testChunk, 1<<20 + 1, (1<<20 + 1) * fullRecord}, {testChunk, 1, -5}, {testChunk, 1 << 20, 1<<63 - 1},
	} {
		body := newTestFile(testID()).body(nil)
		body["chunk_size"], body["chunk_count"], body["encrypted_size"] = tc.chunk, tc.count, tc.size
		c.want(400, u, "POST", "/uploads", body)
	}
	f := newTestFile(testID(), fullRecord, 50)
	c.want(200, u, "POST", "/uploads", f.body(nil))
	for name, r := range map[string]cloudReply{
		"short":      c.put(u, f.content, 0, f.records[0][1:]),
		"long":       c.put(u, f.content, 1, f.records[0]),
		"range":      c.put(u, f.content, 2, f.records[1]),
		"no hash":    c.raw(u, "PUT", "/uploads/"+f.content+"/chunks/1", nil, bytes.NewReader(f.records[1])),
		"bad index":  c.raw(u, "PUT", "/uploads/"+f.content+"/chunks/x", nil, bytes.NewReader(f.records[1])),
		"wrong hash": c.raw(u, "PUT", "/uploads/"+f.content+"/chunks/1", http.Header{"X-Chunk-Sha256": {hex.EncodeToString(make([]byte, 32))}}, bytes.NewReader(f.records[1])),
		"unknown length": c.raw(u, "PUT", "/uploads/"+f.content+"/chunks/1", http.Header{"X-Chunk-Sha256": {hex.EncodeToString(make([]byte, 32))}},
			struct{ *bytes.Reader }{bytes.NewReader(f.records[0])}),
	} {
		if r.status != 400 {
			t.Errorf("%s = %d %s", name, r.status, r.body)
		}
	}
	if n := c.count(`SELECT count(*) FROM upload_chunks`); n != 0 {
		t.Fatalf("%d rejected chunks were kept", n)
	}
	both := f.commit(1)
	both["key_envelope"], both["vault_version"] = symmetric(32), 1
	c.want(400, u, "POST", "/uploads/"+f.content+"/commit", both)
	for _, field := range []string{"records_root", "key_envelope", "vault_version", "meta_envelope", "content_key_envelope", "manifest_envelope"} {
		body := f.commit(nil)
		delete(body, field)
		c.want(400, u, "POST", "/uploads/"+f.content+"/commit", body)
	}
}

func TestReplaceContent(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	old := c.file(u, nil)
	next := newTestFile(old.node, 200)
	c.send(u, next, nil)
	c.want(409, u, "POST", "/uploads/"+next.content+"/commit", next.commit(nil))
	c.want(409, u, "POST", "/uploads/"+next.content+"/commit", next.commit(7))

	open, _, err := c.store.OpenChunk(old.content, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	commit := next.commit(1)
	n := c.want(200, u, "POST", "/uploads/"+next.content+"/commit", commit)
	if n["revision"] != 2.0 || n["content"].(obj)["id"] != next.content {
		t.Fatalf("node = %v", n)
	}
	c.want(200, u, "POST", "/uploads/"+next.content+"/commit", commit)
	got := make([]byte, 100)
	if _, err := open.Read(got); err != nil || !bytes.Equal(got, old.records[0]) {
		t.Fatal("a running download was damaged")
	}
	c.want(404, u, "GET", old.chunk(0), nil)
	if _, _, err := c.store.OpenChunk(old.content, 0); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("old content: %v", err)
	}
	if n := c.count(`SELECT count(*) FROM contents`); n != 1 {
		t.Fatalf("%d contents", n)
	}

	c.want(200, u, "POST", "/nodes/"+next.node+"/copy", copyBody(next, nil))
	third := newTestFile(old.node, 300)
	c.send(u, third, nil)
	c.want(200, u, "POST", "/uploads/"+third.content+"/commit", third.commit(2))
	if _, _, err := c.store.OpenChunk(next.content, 0); err != nil {
		t.Fatalf("content used by a copy was removed: %v", err)
	}
	c.want(409, u, "POST", "/uploads/"+next.content+"/commit", commit)
	c.want(409, u, "POST", "/uploads", newTestFile(c.folder(u, nil), 100).body(nil))
}

func TestCommitChecksTargetAgain(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	folder := c.folder(u, nil)
	f := newTestFile(testID(), 100)
	c.send(u, f, folder)
	path := "/uploads/" + f.content + "/commit"
	c.want(200, u, "POST", "/nodes/"+folder+"/trash", nil)
	c.want(409, u, "POST", path, f.commit(nil))
	c.want(200, u, "POST", "/nodes/"+folder+"/restore", nil)
	c.exec(`UPDATE users SET vault_version = 2`)
	c.want(409, u, "POST", path, f.commit(nil))
	body := f.commit(nil)
	body["vault_version"] = 2
	c.want(200, u, "POST", path, body)
}

func TestCommitCrashRecovery(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	for _, name := range []string{"commit again", "replace a chunk", "abort", "expire"} {
		t.Run(name, func(t *testing.T) {
			f := newTestFile(testID(), fullRecord, 40)
			c.send(u, f, nil)
			// A crash between the move and the transaction leaves exactly this state.
			if err := c.store.Commit(f.content, []int64{fullRecord, 40}); err != nil {
				t.Fatal(err)
			}
			path := "/uploads/" + f.content
			other := newTestFile("", 40).records[0]
			switch name {
			case "replace a chunk":
				if r := c.put(u, f.content, 1, other); r.status != 404 {
					t.Fatalf("different chunk = %d %s", r.status, r.body)
				}
				if r := c.put(u, f.content, 1, f.records[1]); r.status != 204 {
					t.Fatalf("same chunk = %d %s", r.status, r.body)
				}
				fallthrough
			case "commit again":
				c.want(200, u, "POST", path+"/commit", f.commit(nil))
				if r := c.raw(u, "GET", f.chunk(1), nil, nil); !bytes.Equal(r.body, f.records[1]) {
					t.Fatal("wrong content")
				}
				return
			case "abort":
				c.want(204, u, "DELETE", path, nil)
			case "expire":
				c.exec(`UPDATE uploads SET expires_at = 1`)
				c.want(404, u, "GET", path, nil)
				if err := c.service().Expire(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			// Another version of the database may list the object as a content.
			if !c.store.HasObject(f.content) {
				t.Fatal("a moved object was deleted")
			}
			c.want(409, u, "POST", "/uploads", f.body(nil))
		})
	}
}

func TestExpireAndSweep(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	live, dead := newTestFile(testID(), 100), newTestFile(testID(), 100)
	c.send(u, live, nil)
	c.send(u, dead, nil)
	c.exec(`UPDATE uploads SET expires_at = 1 WHERE content_id = ?`, dead.content)
	if err := c.service().Expire(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(c.want(200, u, "GET", "/uploads", nil)["uploads"].([]any)); n != 1 {
		t.Fatalf("%d uploads", n)
	}
	if _, err := os.Stat(filepath.Join(c.uploads, dead.content)); !os.IsNotExist(err) {
		t.Fatalf("expired files: %v", err)
	}
	orphan := testID()
	if err := errors.Join(c.store.Begin(orphan), c.store.Commit(orphan, nil)); err != nil {
		t.Fatal(err)
	}
	object := func(id string) string { return filepath.Join(c.objects, id[:2], id[2:4], id) }
	past := time.Now().Add(-48 * time.Hour)
	for _, dir := range []string{object(f.content), object(orphan), filepath.Join(c.uploads, live.content)} {
		if err := os.Chtimes(dir, past, past); err != nil {
			t.Fatal(err)
		}
	}
	unknown := testID()
	if err := errors.Join(c.store.Begin(unknown), os.Chtimes(filepath.Join(c.uploads, unknown), past, past)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(c.service().Sweep(t.Context()), c.service().PurgeReleased(t.Context())); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(object(orphan)); err != nil {
		t.Fatalf("a job deleted an unknown object: %v", err)
	}
	if _, err := os.Stat(filepath.Join(c.uploads, unknown)); !os.IsNotExist(err) {
		t.Fatalf("unknown upload: %v", err)
	}
	c.want(200, u, "GET", f.chunk(0), nil)
	c.want(200, u, "POST", "/uploads/"+live.content+"/commit", live.commit(nil))
}

func TestLimits(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	c.setting(func(s *admin.Settings) { s.MaxFileBytes = 72 })
	if r := c.call(u, "POST", "/uploads", newTestFile(testID(), 101).body(nil)); r.status != 413 || r.code() != "too_large" {
		t.Fatalf("max file = %d %s", r.status, r.body)
	}
	c.exec(`UPDATE users SET quota_bytes = 14058`)
	c.file(u, nil)
	reserved := newTestFile(testID(), 100)
	c.want(200, u, "POST", "/uploads", reserved.body(nil))
	c.want(200, u, "POST", "/uploads", reserved.body(nil))
	if r := c.call(u, "POST", "/uploads", newTestFile(testID(), 51).body(nil)); r.status != 413 || r.code() != "quota_exceeded" {
		t.Fatalf("quota = %d %s", r.status, r.body)
	}
	c.want(204, u, "DELETE", "/uploads/"+reserved.content, nil)
	c.want(404, u, "DELETE", "/uploads/"+reserved.content, nil)
	c.want(200, u, "POST", "/uploads", newTestFile(testID(), 100).body(nil))
}

func TestQuotaRace(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	c.exec(`UPDATE users SET quota_bytes = 25175`)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if r := c.call(u, "POST", "/uploads", newTestFile(testID(), 100).body(nil)); r.status == 200 {
				accepted.Add(1)
			} else if r.code() != "quota_exceeded" {
				t.Errorf("%d %s", r.status, r.body)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 5 {
		t.Fatalf("%d uploads accepted", accepted.Load())
	}
}

func TestConcurrentUpload(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := newTestFile(testID(), fullRecord, fullRecord, fullRecord, 60)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if r := c.call(u, "POST", "/uploads", f.body(nil)); r.status != 200 {
				t.Errorf("create = %d %s", r.status, r.body)
			}
		})
	}
	wg.Wait()
	commit := f.commit(nil)
	var committed atomic.Int32
	for i, rec := range f.records {
		for range 2 {
			wg.Go(func() {
				// The second copy may arrive after a commit, when the upload is gone.
				if r := c.put(u, f.content, i, rec); r.status != 204 && r.status != 404 {
					t.Errorf("chunk = %d %s", r.status, r.body)
				}
				if r := c.call(u, "POST", "/uploads/"+f.content+"/commit", commit); r.status == 200 {
					committed.Add(1)
				} else if r.status != 409 {
					t.Errorf("commit = %d %s", r.status, r.body)
				}
			})
		}
	}
	wg.Wait()
	if committed.Load() == 0 {
		t.Fatal("nothing was committed")
	}
	for i, rec := range f.records {
		if r := c.raw(u, "GET", f.chunk(i), nil, nil); !bytes.Equal(r.body, rec) {
			t.Fatalf("chunk %d = %d", i, r.status)
		}
	}
}

func TestConcurrentReplaceAndDownload(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				content := c.call(u, "GET", "/nodes/"+f.node, nil).obj["content"].(obj)["id"].(string)
				if r := c.raw(u, "GET", testFile{node: f.node, content: content}.chunk(0), nil, nil); r.status != 200 && r.status != 404 {
					t.Errorf("download = %d %s", r.status, r.body)
				}
			}
		})
	}
	for rev := 1; rev <= 15; rev++ {
		next := newTestFile(f.node, 100)
		c.send(u, next, nil)
		c.want(200, u, "POST", "/uploads/"+next.content+"/commit", next.commit(rev))
	}
	close(stop)
	wg.Wait()
}

func TestStorageFailures(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	up := newTestFile(testID(), 100)
	c.want(200, u, "POST", "/uploads", up.body(nil))

	hide := func(dir string) (back func()) {
		if err := errors.Join(os.Rename(dir, dir+".away"), os.WriteFile(dir, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
		return func() {
			if err := errors.Join(os.Remove(dir), os.Rename(dir+".away", dir)); err != nil {
				t.Fatal(err)
			}
		}
	}
	back := hide(c.uploads)
	failed := newTestFile(testID(), 100)
	c.want(500, u, "POST", "/uploads", failed.body(nil))
	if n := c.count(`SELECT count(*) FROM uploads WHERE content_id = ?`, failed.content); n != 0 {
		t.Fatal("a failed upload kept its reservation")
	}
	if r := c.put(u, up.content, 0, up.records[0]); r.status != 500 {
		t.Fatalf("chunk = %d", r.status)
	}
	back()
	c.want(200, u, "POST", "/uploads", failed.body(nil))
	if r := c.put(u, up.content, 0, up.records[0]); r.status != 204 {
		t.Fatalf("chunk = %d %s", r.status, r.body)
	}

	back = hide(c.objects)
	c.want(500, u, "GET", f.chunk(0), nil)
	c.want(500, u, "POST", "/uploads/"+up.content+"/commit", up.commit(nil))
	c.want(200, u, "GET", "/uploads/"+up.content, nil)
	back()
	c.want(200, u, "POST", "/uploads/"+up.content+"/commit", up.commit(nil))

	object := filepath.Join(c.objects, f.content[:2], f.content[2:4], f.content, "0")
	if err := os.Truncate(object, 10); err != nil {
		t.Fatal(err)
	}
	c.want(500, u, "GET", f.chunk(0), nil)
	if err := os.Remove(object); err != nil {
		t.Fatal(err)
	}
	c.want(410, u, "GET", f.chunk(0), nil)
}

func TestReplacedChunkForgetsOldHashFirst(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := newTestFile(testID(), 100)
	c.send(u, f, nil)
	dir := filepath.Join(c.uploads, f.content)
	if err := errors.Join(os.Remove(filepath.Join(dir, "0")), os.Mkdir(filepath.Join(dir, "0"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if r := c.put(u, f.content, 0, newTestFile("", 100).records[0]); r.status != 500 {
		t.Fatalf("chunk = %d", r.status)
	}
	c.want(409, u, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
	if n := c.count(`SELECT count(*) FROM upload_chunks`); n != 0 {
		t.Fatal("the hash of a replaced record survived")
	}
}

func TestCommitTransactionFailure(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := newTestFile(testID(), 100)
	c.send(u, f, nil)
	c.exec(`CREATE TRIGGER fail BEFORE INSERT ON contents BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	c.want(500, u, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
	c.exec(`DROP TRIGGER fail`)
	c.want(200, u, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
	var sum []byte
	if err := c.db.Read().QueryRow(`SELECT sha256 FROM upload_chunks`).Scan(&sum); err != sql.ErrNoRows {
		t.Fatalf("chunk rows left: %v", err)
	}
	if want := sha256.Sum256(f.records[0]); sha256.Sum256(c.raw(u, "GET", f.chunk(0), nil, nil).body) != want {
		t.Fatal("wrong content")
	}
}
