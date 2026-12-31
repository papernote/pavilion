package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"pavilion/server/internal/admin"
)

func shareItems(nodes ...string) []obj {
	out := make([]obj, len(nodes))
	for i, id := range nodes {
		out[i] = obj{"node_id": id, "key_envelope": symmetric(32)}
	}
	return out
}

func shareBody(f testFile, recipient string, expires any) obj {
	out := obj{"id": testID(), "type": "link", "envelope": symmetric(32), "items": shareItems(f.node), "expires_at": expires}
	if recipient != "" {
		out["type"], out["recipient_id"], out["envelope"] = "user", recipient, hpke()
	}
	return out
}

func in(d time.Duration) int64 { return time.Now().Add(d).UnixMilli() }

func TestUserShare(t *testing.T) {
	c := newCloud(t)
	u, bob, eve := c.user("anna"), c.user("bob"), c.user("eve")
	folder := c.folder(u, nil)
	f := c.file(u, folder)

	found := c.want(200, u, "GET", "/users/lookup?username=BOB", nil)
	if found["id"] != bob.id || found["username"] != "bob" || found["public_key"] == "" {
		t.Fatalf("lookup = %v", found)
	}
	c.want(404, u, "GET", "/users/lookup?username=nobody", nil)
	c.want(400, u, "POST", "/shares", shareBody(f, u.id, nil))
	c.want(404, u, "POST", "/shares", shareBody(f, testID(), nil))
	c.want(404, u, "POST", "/shares", shareBody(testFile{node: testID()}, bob.id, nil))
	c.want(400, u, "POST", "/shares", shareBody(f, bob.id, 1))
	for field, value := range map[string]any{"type": "group", "envelope": symmetric(32), "recipient_id": nil, "id": "1",
		"items": []obj{}} {
		bad := shareBody(f, bob.id, nil)
		bad[field] = value
		c.want(400, u, "POST", "/shares", bad)
	}

	body := shareBody(f, bob.id, in(time.Hour))
	id := body["id"].(string)
	s := c.want(200, u, "POST", "/shares", body)
	if s["recipient"].(obj)["username"] != "bob" {
		t.Fatalf("share = %v", s)
	}
	c.want(200, u, "POST", "/shares", body)
	if n := c.count(`SELECT count(*) FROM events WHERE type = 'share_created'`); n != 1 {
		t.Fatalf("%d events", n)
	}
	changed := shareBody(f, bob.id, nil)
	changed["id"] = id
	c.want(409, u, "POST", "/shares", changed)
	c.want(409, eve, "POST", "/shares", changed)

	chunk := "/shares/" + id + "/nodes/" + f.node + "/chunks/0?content=" + f.content
	incoming := func(want int) obj {
		t.Helper()
		list := c.want(200, bob, "GET", "/shares/incoming", nil)["shares"].([]any)
		if len(list) != want {
			t.Fatalf("%d incoming shares, want %d", len(list), want)
		}
		if want == 0 {
			c.want(404, bob, "GET", chunk, nil)
			return nil
		}
		if r := c.raw(bob, "GET", chunk, nil, nil); !bytes.Equal(r.body, f.records[0]) {
			t.Fatalf("chunk = %d %s", r.status, r.body)
		}
		return list[0].(obj)
	}
	if got := incoming(1); got["owner"].(obj)["id"] != u.id || got["items"].([]any)[0].(obj)["content"].(obj)["id"] != f.content {
		t.Fatalf("incoming = %v", got)
	}
	c.want(404, eve, "GET", chunk, nil)
	c.want(404, u, "GET", chunk, nil)
	c.want(410, testCaller{}, "GET", "/public"+chunk, nil)
	c.want(404, bob, "GET", "/shares/"+id+"/nodes/"+f.node+"/chunks/1?content="+f.content, nil)
	c.want(404, bob, "GET", "/shares/"+id+"/nodes/"+f.node+"/chunks/0", nil)

	c.want(200, u, "POST", "/nodes/"+folder+"/trash", nil)
	incoming(0)
	c.want(409, u, "POST", "/shares", shareBody(f, bob.id, nil))
	c.want(200, u, "POST", "/nodes/"+folder+"/restore", nil)
	incoming(1)
	c.exec(`UPDATE users SET disabled = 1 WHERE id = ?`, u.id)
	incoming(0)
	c.exec(`UPDATE users SET disabled = 0`)
	c.exec(`UPDATE shares SET expires_at = 1`)
	incoming(0)
	c.exec(`UPDATE shares SET expires_at = NULL`)

	old := f
	f = newTestFile(f.node, 200)
	c.send(u, f, nil)
	c.want(200, u, "POST", "/uploads/"+f.content+"/commit", f.commit(1))
	c.want(404, bob, "GET", "/shares/"+id+"/nodes/"+f.node+"/chunks/0?content="+old.content, nil)
	chunk = "/shares/" + id + "/nodes/" + f.node + "/chunks/0?content=" + f.content
	incoming(1)

	c.want(404, eve, "DELETE", "/shares/"+id, nil)
	c.want(204, bob, "DELETE", "/shares/"+id, nil)
	c.want(404, bob, "DELETE", "/shares/"+id, nil)
	incoming(0)
	again := shareBody(f, bob.id, nil)
	c.want(200, u, "POST", "/shares", again)
	c.want(204, u, "DELETE", "/shares/"+again["id"].(string), nil)
	incoming(0)
	if c.count(`SELECT count(*) FROM events WHERE type = 'share_revoked' AND user_id = ?`, u.id) != 1 ||
		c.count(`SELECT count(*) FROM events WHERE type = 'share_removed' AND user_id = ?`, bob.id) != 1 {
		t.Fatal("missing events")
	}
}

func TestPublicShare(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	body := shareBody(f, "", nil)
	c.want(200, u, "POST", "/shares", body)
	path := "/public/shares/" + body["id"].(string)
	chunk := path + "/nodes/" + f.node + "/chunks/0?content=" + f.content
	check := func(status int) obj {
		t.Helper()
		if r := c.raw(testCaller{}, "GET", chunk, nil, nil); r.status != status || status == 200 && !bytes.Equal(r.body, f.records[0]) {
			t.Fatalf("chunk = %d %s", r.status, r.body)
		}
		return c.want(status, testCaller{}, "GET", path, nil)
	}
	if got := check(200); got["envelope"] != body["envelope"] || got["expires_at"] != nil {
		t.Fatalf("share = %v", got)
	}
	c.want(404, testCaller{}, "GET", path+"/nodes/"+f.node+"/chunks/0?content="+testID(), nil)
	c.want(410, testCaller{}, "GET", "/public/shares/"+testID(), nil)
	c.want(410, testCaller{}, "GET", "/public/shares/x", nil)

	c.setting(func(s *admin.Settings) { s.PublicLinksEnabled = false })
	check(410)
	c.want(403, u, "POST", "/shares", shareBody(f, "", nil))
	c.setting(func(s *admin.Settings) { s.PublicLinksEnabled, s.MaxLinkTTLDays = true, 7 })
	if p := c.want(200, u, "GET", "/shares", nil)["link_policy"].(map[string]any); p["enabled"] != true || p["max_ttl_days"] != 7.0 {
		t.Fatalf("link policy = %v", p)
	}
	if got := check(200); got["expires_at"] == nil {
		t.Fatal("the policy does not limit an old link")
	}
	c.want(400, u, "POST", "/shares", shareBody(f, "", nil))
	c.want(400, u, "POST", "/shares", shareBody(f, "", in(8*24*time.Hour)))
	c.want(200, u, "POST", "/shares", shareBody(f, "", in(7*24*time.Hour)))
	c.exec(`UPDATE shares SET created_at = ? WHERE id = ?`, in(-8*24*time.Hour), body["id"])
	check(410)
	c.setting(func(s *admin.Settings) { s.MaxLinkTTLDays = 0 })
	check(200)

	c.exec(`UPDATE shares SET expires_at = 1`)
	check(410)
	c.exec(`UPDATE shares SET expires_at = NULL`)
	c.exec(`UPDATE users SET disabled = 1`)
	check(410)
	c.exec(`UPDATE users SET disabled = 0`)
	c.want(200, u, "POST", "/nodes/"+f.node+"/trash", nil)
	check(410)
	c.want(200, u, "POST", "/nodes/"+f.node+"/restore", nil)
	check(200)
	c.want(204, u, "DELETE", "/shares/"+body["id"].(string), nil)
	check(410)

	c.want(200, u, "POST", "/nodes/"+f.node+"/trash", nil)
	c.want(204, u, "DELETE", "/nodes/"+f.node, nil)
	if n := c.count(`SELECT count(*) FROM shares`); n != 0 {
		t.Fatalf("%d shares of a deleted file", n)
	}
}

func TestEndedShareIDsStayTaken(t *testing.T) {
	c := newCloud(t)
	anna, mallory := c.user("anna"), c.user("mallory")
	revoked, emptied := c.file(anna, nil), c.file(anna, nil)
	first, second := shareBody(revoked, "", nil), shareBody(emptied, "", nil)
	c.want(200, anna, "POST", "/shares", first)
	c.want(200, anna, "POST", "/shares", second)
	c.want(204, anna, "DELETE", "/shares/"+first["id"].(string), nil)
	// The last file of a share takes the share with it.
	c.want(200, anna, "POST", "/nodes/"+emptied.node+"/trash", nil)
	c.want(204, anna, "DELETE", "/nodes/"+emptied.node, nil)
	for _, ended := range []obj{first, second} {
		body := shareBody(c.file(mallory, nil), "", nil)
		body["id"] = ended["id"]
		c.want(409, mallory, "POST", "/shares", body)
		c.want(410, testCaller{}, "GET", "/public/shares/"+ended["id"].(string), nil)
	}
	c.want(409, anna, "POST", "/shares", first)
}

func TestShareOfFolders(t *testing.T) {
	c := newCloud(t)
	u, bob := c.user("anna"), c.user("bob")
	outer := c.folder(u, nil)
	folder := c.folder(u, outer)
	inner := c.folder(u, folder)
	one, two, other := c.file(u, folder), c.file(u, inner), c.file(u, outer)
	single := c.file(u, nil)

	repeated := shareBody(one, bob.id, nil)
	repeated["items"] = shareItems(one.node, one.node)
	c.want(400, u, "POST", "/shares", repeated)
	missing := shareBody(one, bob.id, nil)
	missing["items"] = shareItems(one.node, testID())
	c.want(404, u, "POST", "/shares", missing)
	if n := c.count(`SELECT count(*) FROM shares`); n != 0 {
		t.Fatal("a refused share was stored in part")
	}

	for _, recipient := range []string{bob.id, ""} {
		body := shareBody(one, recipient, nil)
		body["items"] = shareItems(folder, inner, one.node, two.node, single.node)
		id := body["id"].(string)
		s := c.want(200, u, "POST", "/shares", body)
		if len(s["node_ids"].([]any)) != 2 || s["item_count"] != 5.0 {
			t.Fatalf("share = %v", s)
		}
		c.want(200, u, "POST", "/shares", body)
		body["items"] = shareItems(folder)
		c.want(409, u, "POST", "/shares", body)

		reader, path := bob, "/shares/"+id
		if recipient == "" {
			reader, path = testCaller{}, "/public/shares/"+id
		}
		parents := func(want int) map[string]any {
			t.Helper()
			out := map[string]any{}
			for _, item := range c.want(200, reader, "GET", path, nil)["items"].([]any) {
				out[item.(obj)["node_id"].(string)] = item.(obj)["parent_id"]
			}
			if len(out) != want {
				t.Fatalf("items = %v, want %d", out, want)
			}
			return out
		}
		got := parents(5)
		if got[folder] != nil || got[single.node] != nil || got[inner] != folder || got[one.node] != folder || got[two.node] != inner {
			t.Fatalf("parents = %v", got)
		}
		chunk := func(f testFile) int {
			return c.raw(reader, "GET", path+"/nodes/"+f.node+"/chunks/0?content="+f.content, nil, nil).status
		}
		if chunk(one) != 200 || chunk(two) != 200 || chunk(single) != 200 || chunk(other) == 200 {
			t.Fatal("wrong files are served")
		}
		if r := c.raw(reader, "GET", path+"/nodes/"+one.node+"/chunks/0?content="+two.content, nil, nil); r.status != 404 {
			t.Fatalf("content of another item = %d", r.status)
		}

		added := c.file(u, folder)
		parents(5)
		if chunk(added) == 200 {
			t.Fatal("a file added later is served")
		}
		c.want(200, u, "POST", "/nodes/"+inner+"/trash", nil)
		parents(3)
		if chunk(two) == 200 {
			t.Fatal("a trashed file is served")
		}
		c.want(200, u, "POST", "/nodes/"+inner+"/restore", nil)
		parents(5)
	}

	list := c.want(200, bob, "GET", "/shares/incoming", nil)["shares"].([]any)
	if len(list) != 1 || len(list[0].(obj)["items"].([]any)) != 2 || list[0].(obj)["file_count"] != 3.0 {
		t.Fatalf("incoming = %v", list)
	}
	for _, id := range []string{outer, single.node} {
		c.want(200, u, "POST", "/nodes/"+id+"/trash", nil)
		c.want(204, u, "DELETE", "/nodes/"+id, nil)
	}
	if n := c.count(`SELECT (SELECT count(*) FROM shares) + (SELECT count(*) FROM share_items)`); n != 0 {
		t.Fatalf("%d rows of shares without files", n)
	}
	if n := c.used(u); n != 0 {
		t.Fatalf("%d bytes counted for nothing", n)
	}
}

func TestPublicSharesAreLimitedPerAddress(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	body := shareBody(f, "", nil)
	c.want(200, u, "POST", "/shares", body)
	path := "/public/shares/" + body["id"].(string)
	from := func(ip, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://cloud.example"+InternalPrefix+path, nil)
		r.RemoteAddr = ip + ":1000"
		w := httptest.NewRecorder()
		c.handler.ServeHTTP(w, r)
		return w
	}
	limited := false
	for range 3 * publicBurst {
		if w := from("192.0.2.1", path); w.Code == http.StatusTooManyRequests {
			limited = w.Header().Get("Retry-After") != ""
			break
		}
	}
	if !limited {
		t.Fatal("one address is never slowed down")
	}
	if w := from("192.0.2.2", path+"/nodes/"+f.node+"/chunks/0?content="+f.content); w.Code != 200 {
		t.Fatalf("another address = %d", w.Code)
	}
	c.want(200, u, "GET", "/shares", nil)
}

type discardResponse struct {
	header http.Header
	size   int
}

func (d *discardResponse) Header() http.Header         { return d.header }
func (d *discardResponse) Write(p []byte) (int, error) { d.size += len(p); return len(p), nil }
func (d *discardResponse) WriteHeader(int)             {}

// peakMemory requests a path and measures how much the heap grows meanwhile.
func (c *cloud) peakMemory(u testCaller, path string) (*discardResponse, int64) {
	runtime.GC()
	var before, now runtime.MemStats
	runtime.ReadMemStats(&before)
	stop, peak := make(chan struct{}), make(chan uint64)
	go func() {
		var highest uint64
		for {
			select {
			case <-stop:
				peak <- highest
				return
			case <-time.After(2 * time.Millisecond):
				runtime.ReadMemStats(&now)
				highest = max(highest, now.HeapInuse)
			}
		}
	}()
	w := &discardResponse{header: http.Header{}}
	r := httptest.NewRequest("GET", "https://cloud.example"+InternalPrefix+path, nil)
	c.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), testCallerKey{}, u)))
	close(stop)
	return w, int64(<-peak) - int64(before.HeapInuse)
}

func TestLargeSharesUseLittleMemory(t *testing.T) {
	const nodes, meta, shares = 400, 64 << 10, 5
	c := newCloud(t)
	u, bob := c.user("anna"), c.user("bob")
	c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at)
		SELECT lower(hex(randomblob(16))), ?, 'folder', zeroblob(62), zeroblob(?), 0, 0 FROM n`, nodes, u.id, meta)
	items := shareItems(c.ids(u, "parent=root")...)
	link := testID()
	c.want(200, u, "POST", "/shares", obj{"id": link, "type": "link", "envelope": symmetric(32), "items": items})
	for range shares {
		c.want(200, u, "POST", "/shares", obj{"id": testID(), "type": "user", "recipient_id": bob.id, "envelope": hpke(), "items": items})
	}
	for path, atLeast := range map[string]int{"/public/shares/" + link: nodes * meta, "/shares/incoming": shares * nodes * meta} {
		w, used := c.peakMemory(bob, path)
		if used > 24<<20 {
			t.Errorf("%s used %d MiB of memory", path, used>>20)
		}
		if w.size < atLeast {
			t.Errorf("%s sent only %d bytes", path, w.size)
		}
	}
}

func TestShareList(t *testing.T) {
	c := newCloud(t)
	u, bob := c.user("anna"), c.user("bob")
	const policy = `,"link_policy":{"enabled":true,"max_ttl_days":0}}`
	if r := c.raw(u, "GET", "/shares", nil, nil); string(r.body) != `{"shares":[]`+policy {
		t.Fatalf("no shares = %s", r.body)
	}
	folder := c.folder(u, nil)
	inner, single := c.file(u, folder), c.file(u, nil)
	link := shareBody(single, "", nil)
	person := shareBody(single, bob.id, 1<<50)
	person["items"] = shareItems(folder, inner.node)
	c.want(200, u, "POST", "/shares", link)
	c.want(200, u, "POST", "/shares", person)
	c.exec(`UPDATE shares SET created_at = CASE type WHEN 'user' THEN 7 ELSE 8 END`)
	want := `{"shares":[{"id":"` + link["id"].(string) + `","node_ids":["` + single.node + `"],"item_count":1,"type":"link","recipient":null,"created_at":8,"expires_at":null},` +
		`{"id":"` + person["id"].(string) + `","node_ids":["` + folder + `"],"item_count":2,"type":"user","recipient":{"id":"` + bob.id + `","username":"bob"},"created_at":7,"expires_at":1125899906842624}]` + policy
	if r := c.raw(u, "GET", "/shares", nil, nil); r.status != 200 || string(r.body) != want {
		t.Fatalf("list = %s\nwant %s", r.body, want)
	}
	if r := c.raw(bob, "GET", "/shares", nil, nil); string(r.body) != `{"shares":[]`+policy {
		t.Fatalf("another user sees %s", r.body)
	}
	c.want(401, testCaller{}, "GET", "/shares", nil)
}

func TestManySharesUseLittleMemory(t *testing.T) {
	const shares, envelope = 3000, 16 << 10
	c := newCloud(t)
	u := c.user("anna")
	node := c.folder(u, nil)
	// Envelopes larger than real ones make a list that is kept in memory easy to notice.
	c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO shares (id, owner_id, type, envelope, created_at) SELECT lower(hex(randomblob(16))), ?, 'link', zeroblob(?), i FROM n`, shares, u.id, envelope)
	c.exec(`INSERT INTO share_items (share_id, node_id, owner_id, key_envelope) SELECT id, ?, owner_id, zeroblob(62) FROM shares`, node)
	w, used := c.peakMemory(u, "/shares")
	if used > shares*envelope/3 {
		t.Errorf("used %d MiB of memory", used>>20)
	}
	if w.size < shares*150 {
		t.Errorf("sent only %d bytes", w.size)
	}
}
