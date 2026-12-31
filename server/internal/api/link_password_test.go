package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pavilion/server/internal/admin"
)

func linkPassword() obj {
	proof := symmetric(2)
	return obj{"kdf": obj{"alg": "argon2id", "m": 65536, "t": 3, "p": 1, "salt": b64(make([]byte, 16))}, "proof": proof}
}

func TestLinkPassword(t *testing.T) {
	c := newCloud(t)
	u, bob := c.user("anna"), c.user("bob")
	f := c.file(u, nil)
	body := shareBody(f, "", nil)
	password := linkPassword()
	body["password"] = password
	id := body["id"].(string)
	if s := c.want(200, u, "POST", "/shares", body); s["has_password"] != true {
		t.Fatalf("share = %v", s)
	}
	c.want(200, u, "POST", "/shares", body)
	other := shareBody(f, "", nil)
	other["id"], other["envelope"], other["items"] = id, body["envelope"], body["items"]
	c.want(409, u, "POST", "/shares", other)
	if stored := c.count(`SELECT count(*) FROM shares WHERE instr(CAST(password_hash AS TEXT), ?) > 0`, password["proof"]); stored != 0 {
		t.Fatal("the proof itself is stored")
	}

	path := "/public/shares/" + id
	chunk := path + "/nodes/" + f.node + "/chunks/0?content=" + f.content
	get := func(path, access string) cloudReply {
		return c.raw(testCaller{}, "GET", path, http.Header{linkAccessHeader: {access}}, nil)
	}
	locked := func(access string) {
		t.Helper()
		r := get(path, access)
		if r.status != 200 || len(r.obj) != 2 || r.obj["id"] != id || r.obj["kdf"].(obj)["salt"] != password["kdf"].(obj)["salt"] {
			t.Fatalf("a locked link sends %d %s", r.status, r.body)
		}
		if r := get(chunk, access); r.status != 401 || r.code() != "unauthorized" {
			t.Fatalf("chunk of a locked link = %d %s", r.status, r.body)
		}
	}
	unlock := func(status int, id string, proof any) obj {
		t.Helper()
		return c.want(status, testCaller{}, "POST", "/public/shares/"+id+"/unlock", obj{"proof": proof})
	}

	locked("")
	locked("not base64!")
	unlock(400, id, "")
	unlock(403, id, linkPassword()["proof"])
	access := unlock(200, id, password["proof"])["access"].(string)
	if r := get(path, access); r.obj["envelope"] != body["envelope"] || len(r.obj["items"].([]any)) != 1 {
		t.Fatalf("an unlocked link sends %s", r.body)
	}
	if r := get(chunk, access); !bytes.Equal(r.body, f.records[0]) {
		t.Fatalf("chunk = %d", r.status)
	}
	locked(strings.Repeat("A", len(access)))

	second := shareBody(f, "", nil)
	second["password"] = password
	c.want(200, u, "POST", "/shares", second)
	if r := get("/public/shares/"+second["id"].(string), access); r.obj["items"] != nil {
		t.Fatal("the access to one link opens another")
	}
	plain := shareBody(f, "", nil)
	if s := c.want(200, u, "POST", "/shares", plain); s["has_password"] != nil {
		t.Fatalf("share without a password = %v", s)
	}
	unlock(410, plain["id"].(string), password["proof"])
	unlock(410, testID(), password["proof"])

	person := shareBody(f, bob.id, nil)
	person["password"] = password
	c.want(400, u, "POST", "/shares", person)
	weak := shareBody(f, "", nil)
	weak["password"] = obj{"kdf": obj{"alg": "argon2id", "m": 1024, "t": 1, "p": 1, "salt": b64(make([]byte, 16))}, "proof": password["proof"]}
	c.want(400, u, "POST", "/shares", weak)

	c.setting(func(s *admin.Settings) { s.PublicLinksEnabled = false })
	if r := get(path, access); r.status != 410 {
		t.Fatalf("links are off, but the link answers %d", r.status)
	}
	c.setting(func(s *admin.Settings) { s.PublicLinksEnabled = true })
	c.want(204, u, "DELETE", "/shares/"+id, nil)
	if r := get(chunk, access); r.status != 410 {
		t.Fatalf("a revoked link answers %d", r.status)
	}
	unlock(410, id, password["proof"])
}

func TestLinkPasswordGuesses(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	body, password := shareBody(c.file(u, nil), "", nil), linkPassword()
	body["password"] = password
	c.want(200, u, "POST", "/shares", body)
	from := func(ip string, proof any) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://cloud.example"+InternalPrefix+"/public/shares/"+body["id"].(string)+"/unlock",
			strings.NewReader(`{"proof":"`+proof.(string)+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = ip + ":1000"
		w := httptest.NewRecorder()
		c.handler.ServeHTTP(w, r)
		return w
	}
	wrong := linkPassword()["proof"]
	guessed := 0
	for ; guessed < 20; guessed++ {
		if w := from("192.0.2.1", wrong); w.Code == http.StatusTooManyRequests {
			if w.Header().Get("Retry-After") == "" {
				t.Fatal("no time to wait")
			}
			break
		}
	}
	if guessed < 3 || guessed > 6 {
		t.Fatalf("%d wrong passwords in a row were checked", guessed)
	}
	if w := from("192.0.2.1", password["proof"]); w.Code != http.StatusTooManyRequests {
		t.Fatalf("a guess during the wait = %d", w.Code)
	}
	if w := from("192.0.2.2", password["proof"]); w.Code != 200 {
		t.Fatalf("another visitor is locked out: %d", w.Code)
	}
}

func TestLinkAccessEndsWithTheServer(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	body, password := shareBody(c.file(u, nil), "", nil), linkPassword()
	body["password"] = password
	c.want(200, u, "POST", "/shares", body)
	path := "/public/shares/" + body["id"].(string)
	access := c.want(200, testCaller{}, "POST", path+"/unlock", obj{"proof": password["proof"]})["access"].(string)
	open := func() bool {
		return c.raw(testCaller{}, "GET", path, http.Header{linkAccessHeader: {access}}, nil).obj["items"] != nil
	}
	if !open() {
		t.Fatal("the access does not work")
	}
	c.serve()
	if open() {
		t.Fatal("the access outlives the server")
	}
}
