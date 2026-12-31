package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pavilion/server/internal/identity"
)

type stalledBody struct {
	io.Reader
	started, release chan struct{}
	waited           bool
}

func (s *stalledBody) Read(p []byte) (int, error) {
	if !s.waited {
		s.waited = true
		close(s.started)
		<-s.release
	}
	return s.Reader.Read(p)
}

// stall sends a request whose body arrives only when finish is called.
func stall(h http.Handler, r *http.Request) (finish func() (int, string)) {
	raw, _ := io.ReadAll(r.Body)
	body := &stalledBody{Reader: bytes.NewReader(raw), started: make(chan struct{}), release: make(chan struct{})}
	r.Body = io.NopCloser(body)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { h.ServeHTTP(w, r); close(done) }()
	<-body.started
	return func() (int, string) {
		close(body.release)
		<-done
		return w.Code, w.Body.String()
	}
}

func TestStalledRequestAfterDemotion(t *testing.T) {
	s := newSite(t)
	boss, eve := s.admin(), s.member("eve")
	path := "/admin/users/" + eve.id
	boss.want(200, "PATCH", path, obj{"role": "admin"})
	stalled := map[string]func() (int, string){}
	for name, r := range map[string]*http.Request{
		"promote":  eve.request("PATCH", path, obj{"role": "admin", "disabled": false}),
		"disable":  eve.request("PATCH", "/admin/users/"+boss.id, obj{"disabled": true}),
		"settings": eve.request("PATCH", "/admin/settings", obj{"external_api_enabled": true}),
		"invite":   eve.request("POST", "/admin/invites", obj{}),
	} {
		stalled[name] = stall(s.handler, r)
	}
	boss.want(200, "PATCH", path, obj{"role": "user"})
	for name, finish := range stalled {
		if code, text := finish(); code != 403 {
			t.Errorf("%s = %d %s", name, code, text)
		}
	}
	if n := s.number(`SELECT count(*) FROM users WHERE role = 'admin' AND disabled = 0`) + s.number(`SELECT count(*) FROM invites`); n != 1 {
		t.Errorf("a demoted administrator changed something: %d", n)
	}
}

func TestStalledRequestAfterRevocation(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	b := p.elsewhere()
	path := "/devices/" + p.addDevice(b)["id"].(string)
	node := obj{"id": testID(), "parent_id": nil, "vault_version": 1, "key_envelope": symmetric(32), "meta_envelope": symmetric(40)}
	stalled := map[string]func() (int, string){}
	for name, r := range map[string]*http.Request{
		"token":    b.request("POST", "/tokens", obj{"name": "x", "scopes": []string{"files:read"}}),
		"node":     b.request("POST", "/nodes", node),
		"password": b.request("POST", "/account/password", p.passwordChange(1)),
		"rotation": b.request("POST", "/vault/rotate", p.rotation(1)),
	} {
		stalled[name] = stall(s.handler, r)
	}
	p.want(204, "DELETE", path, nil)
	for name, finish := range stalled {
		if code, text := finish(); code != 401 {
			t.Errorf("%s = %d %s", name, code, text)
		}
	}
	if n := s.number(`SELECT (SELECT count(*) FROM api_tokens) + (SELECT count(*) FROM nodes)`); n != 0 {
		t.Errorf("a revoked device created %d objects", n)
	}
}

func TestStalledExternalRequest(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	request := func(secret string, id int) *http.Request {
		r := httptest.NewRequest("POST", "https://cloud.example/api/v1/external/devices", strings.NewReader(deviceBody(id)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+secret)
		return r
	}
	tok, secret := e.token()
	finish := stall(e.handler, request(secret, 70))
	if err := e.tokens.Delete(t.Context(), e.as, tok.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if code, text := finish(); code != 401 {
		t.Errorf("deleted token = %d %s", code, text)
	}
	_, secret = e.token(identity.FilesRead)
	finish = stall(e.handler, request(secret, 71))
	e.enable(false)
	if code, text := finish(); code != 403 || !strings.Contains(text, "external_api_disabled") {
		t.Errorf("disabled API = %d %s", code, text)
	}
}

func TestStalledRequestOverTCP(t *testing.T) {
	s := newSite(t)
	boss, eve := s.admin(), s.member("eve")
	path := "/admin/users/" + eve.id
	boss.want(200, "PATCH", path, obj{"role": "admin"})
	srv := httptest.NewServer(s.handler)
	defer srv.Close()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	body, _ := json.Marshal(obj{"role": "admin", "disabled": false})
	cookies := eve.request("PATCH", path, nil).Header["Cookie"]
	fmt.Fprintf(conn, "PATCH /api/v1%s HTTP/1.1\r\nHost: cloud.example\r\nOrigin: https://cloud.example\r\nContent-Type: application/json\r\n"+
		"X-CSRF-Token: %s\r\nCookie: %s\r\nContent-Length: %d\r\n\r\n%s", path, eve.csrf, strings.Join(cookies, "; "), len(body), body[:1])
	time.Sleep(100 * time.Millisecond)
	boss.want(200, "PATCH", path, obj{"role": "user", "disabled": true})
	conn.Write(body[1:])
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 401 || s.number(`SELECT count(*) FROM users WHERE id = ? AND (role = 'admin' OR disabled = 0)`, eve.id) != 0 {
		t.Errorf("status %d", res.StatusCode)
	}
}

// failingBody proves that the server never reads a body it should refuse first.
type failingBody struct{ t *testing.T }

func (f failingBody) Read([]byte) (int, error) {
	f.t.Error("the body was read")
	return 0, io.ErrUnexpectedEOF
}

func TestBodyIsNotReadWithoutAccess(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	guest := s.browser()
	for name, r := range map[string]*http.Request{
		"guest":    guest.request("POST", "/tokens", obj{}),
		"no csrf":  s.browser().request("POST", "/tokens", obj{}),
		"rotation": p.request("POST", "/vault/rotate", obj{}),
	} {
		if name == "no csrf" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: p.cookies[sessionCookie]})
		}
		if name == "rotation" {
			r.ContentLength = DefaultBodyLimit + 1
		}
		r.Body = io.NopCloser(failingBody{t})
		if code, _ := guest.send(r); code < 400 {
			t.Errorf("%s = %d", name, code)
		}
	}
}

func TestPublicBodiesAreSmall(t *testing.T) {
	s := newSite(t)
	s.admin()
	for _, path := range []string{"/auth/prelogin", "/auth/register", "/auth/login", "/auth/passkey/finish", "/auth/recovery/start", "/auth/recovery/finish"} {
		s.browser().wantCode("too_large", "POST", path, obj{"username": strings.Repeat("a", publicBodyLimit)})
	}
	raw, _ := json.Marshal(s.person("somebody").registration)
	if len(raw) > publicBodyLimit/4 {
		t.Errorf("a registration takes %d bytes", len(raw))
	}
}

func TestSessionCookieRemovesNoDevice(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	b := p.elsewhere()
	d := p.addDevice(b)
	devices := func(id any) int64 { return s.number(`SELECT count(*) FROM devices WHERE id = ?`, id) }

	thief := s.browser()
	thief.cookies = map[string]string{sessionCookie: b.cookies[sessionCookie]}
	thief.want(200, "GET", "/session", nil)
	p.addDevice(thief)
	if devices(d["id"]) != 1 {
		t.Fatal("a session cookie alone removed a device")
	}

	// With its cookie, a browser that registers again replaces its old device.
	own := p.elsewhere()
	first := p.addDevice(own)
	last := p.addDevice(own)
	if devices(first["id"]) != 0 {
		t.Error("the replaced device is still there")
	}
	if st := own.want(200, "GET", "/session", nil); st["device"].(obj)["id"] != last["id"] {
		t.Errorf("session = %v", st)
	}
}

func TestSessionCookieGainsNoDevice(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	thief := s.browser()
	thief.cookies = map[string]string{sessionCookie: p.cookies[sessionCookie]}
	if st := thief.want(200, "GET", "/session", nil); st["device"] != nil || st["vault"] != nil {
		t.Errorf("session = %v", st)
	}
	guess := p.deviceAdded(newDeviceBody())
	guess["current_auth_key"] = random32()
	thief.wantCode("forbidden", "POST", "/devices", guess)
	thief.wantCode("forbidden", "POST", "/vault/unlock", obj{"current_auth_key": random32()})
	thief.wantCode("device_required", "GET", "/vault/keys", nil)
	p.want(200, "GET", "/vault/keys", nil)
}

func TestRotationLimits(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	if small, large := rotationLimit(0), rotationLimit(10_000_000); small != 1<<20 || large != 256<<20 {
		t.Errorf("limits = %d %d", small, large)
	}

	body := p.rotation(1)
	delete(body, "nodes")
	raw, _ := json.Marshal(body)
	large := append(raw[:len(raw)-1], `,"nodes":[`...)
	large = append(large, bytes.Repeat([]byte("{},"), 8<<20)...)
	send := func(length int64) (int, string) {
		r := p.request("POST", "/vault/rotate", nil)
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(large)), length
		return p.send(r)
	}
	if code, text := send(int64(len(large))); code != 413 {
		t.Errorf("declared size: %d %s", code, text)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if code, text := send(-1); code != 400 {
		t.Errorf("unknown size: %d %s", code, text)
	}
	runtime.ReadMemStats(&after)
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 150 {
		t.Errorf("%d MiB allocated", used)
	}

	// Text that is no valid node must not be reached when the password before it is wrong.
	wrong := p.rotation(1)
	wrong["current_auth_key"], wrong["nodes"] = random32(), []int{1}
	p.wantCode("forbidden", "POST", "/vault/rotate", wrong)
	valid := nodesLast(p.rotation(1))
	first, _ := json.Marshal(p.rotation(1))
	for name, bad := range map[string]string{
		"empty": ``, "list": `[]`, "null nodes": string(valid[:len(valid)-3]) + `null}`, "unknown": `{"x":1}`, "trailing": string(valid) + `{}`,
		"cut": string(valid[:len(valid)-1]), "duplicate": `{"from_version":1,"from_version":1}`, "no nodes": `{"from_version":1}`,
		"nodes first": string(first), "field after nodes": string(valid[:len(valid)-1]) + `,"x":1}`,
	} {
		r := p.request("POST", "/vault/rotate", nil)
		r.Body, r.ContentLength = io.NopCloser(strings.NewReader(bad)), int64(len(bad))
		if code, text := p.send(r); code != 400 {
			t.Errorf("%s: %d %s", name, code, text)
		}
	}
	p.wantCode("conflict", "POST", "/vault/rotate", p.rotation(1, testID()))
	p.want(204, "POST", "/vault/rotate", p.rotation(1))
}

func TestStalledRotationBlocksNobodyElse(t *testing.T) {
	s := newSite(t)
	victim, m := s.admin(), s.member("mallory")
	node := testID()
	m.want(200, "POST", "/nodes", obj{"id": node, "parent_id": nil, "vault_version": 1, "key_envelope": symmetric(32), "meta_envelope": symmetric(40)})
	// stallAfter delivers the first n bytes, then waits; the length keeps the body out of holdBody.
	stallAfter := func(body []byte, n int) (finish func() int) {
		rest := &stalledBody{Reader: bytes.NewReader(body[n:]), started: make(chan struct{}), release: make(chan struct{})}
		r := m.request("POST", "/vault/rotate", nil)
		r.Body, r.ContentLength = io.NopCloser(io.MultiReader(bytes.NewReader(body[:n]), rest)), DefaultBodyLimit+1
		w, done := httptest.NewRecorder(), make(chan struct{})
		go func() { s.handler.ServeHTTP(w, r); close(done) }()
		<-rest.started
		return func() int { close(rest.release); <-done; return w.Code }
	}
	wrong := m.rotation(1, node)
	wrong["current_auth_key"] = random32()
	unproven := stallAfter(nodesLast(wrong), 100)
	body := nodesLast(m.rotation(1, node))
	proven := stallAfter(body, bytes.Index(body, []byte(`"nodes":[`))+9)

	rotation := victim.rotation(1)
	victim.want(204, "POST", "/vault/rotate", rotation)
	for range 25 {
		m.wantCode("rate_limited", "POST", "/vault/rotate", m.rotation(1, node))
	}
	if code := unproven(); code != 403 {
		t.Errorf("wrong password = %d", code)
	}
	if code := proven(); code != 204 {
		t.Errorf("refused attempts were charged or the slot was lost: %d", code)
	}
}

type deadlineRecorder struct {
	http.ResponseWriter
	read time.Time
}

func (d *deadlineRecorder) SetReadDeadline(t time.Time) error { d.read = t; return nil }

func TestRotationPace(t *testing.T) {
	w := &deadlineRecorder{ResponseWriter: httptest.NewRecorder()}
	in := newRotationReader(w, strings.NewReader(strings.Repeat("x", 1<<20)))
	start := in.source.start
	in.source.allowed = 1 << 20
	buf := make([]byte, 1<<19)
	in.source.Read(buf)
	if got := w.read.Sub(start); got != rotationGrace {
		t.Errorf("first deadline after %s", got)
	}
	in.source.Read(buf)
	if got := w.read.Sub(start); got != rotationGrace+8*time.Second {
		t.Errorf("deadline after 512 KiB is %s", got)
	}

	for _, body := range []string{`{"auth_key":"` + strings.Repeat("A", 1<<20) + `"}`, strings.Repeat(" ", 1<<20)} {
		in := newRotationReader(w, strings.NewReader(body))
		if _, err := in.fields(&rotationBody{}); err == nil || in.source.total > rotationValueLimit+100 {
			t.Errorf("%d bytes were read: %v", in.source.total, err)
		}
	}

	var budget memoryBudget
	if !budget.take(rotationMemory) || budget.take(1) || !budget.take(0) {
		t.Error("the budget is not enforced")
	}
	budget.give(rotationMemory)
	if !budget.take(1) {
		t.Error("the budget was not returned")
	}
}

func TestVaultKeysMemory(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	s.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 50000)
		INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at)
		SELECT lower(hex(randomblob(16))), ?, 'folder', zeroblob(62), zeroblob(286), 0, 0 FROM n`, p.id)
	if n := len(p.want(200, "GET", "/vault/keys", nil)["nodes"].([]any)); n != 50000 {
		t.Fatalf("%d nodes", n)
	}
	runtime.GC()
	var before, m runtime.MemStats
	runtime.ReadMemStats(&before)
	var peak uint64
	stop := make(chan struct{})
	var watch, requests sync.WaitGroup
	watch.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				runtime.ReadMemStats(&m)
				peak = max(peak, m.HeapInuse)
			}
		}
	})
	var served atomic.Int32
	for range 10 {
		r := p.request("GET", "/vault/keys", nil)
		requests.Go(func() {
			w := httptest.NewRecorder()
			w.Body = nil
			s.handler.ServeHTTP(w, r)
			switch w.Code {
			case 200:
				served.Add(1)
			case 429:
			default:
				t.Errorf("status %d", w.Code)
			}
		})
	}
	requests.Wait()
	close(stop)
	watch.Wait()
	if grown := (int64(peak) - int64(before.HeapInuse)) >> 20; grown > 40 {
		t.Errorf("the heap grew by %d MiB", grown)
	}
	if served.Load() == 0 {
		t.Error("nobody got the list")
	}
}

func TestLoggedPathIsTruncated(t *testing.T) {
	s := newSite(t)
	r := httptest.NewRequest("GET", "https://evil.example/"+strings.Repeat("%01", 20000), nil)
	r.Method = strings.Repeat("M", 20000)
	s.handler.ServeHTTP(httptest.NewRecorder(), r)
	if n := s.logs.Len(); n == 0 || n > 3000 {
		t.Errorf("%d bytes logged", n)
	}
}

func TestCreationIsLimited(t *testing.T) {
	s := newSite(t)
	boss, m := s.admin(), s.member("mallory")
	token := func() obj { return obj{"name": "x", "scopes": []string{}} }
	m.untilLimited(31, "POST", "/tokens", token)
	boss.want(200, "POST", "/tokens", token())
	boss.untilLimited(31, "POST", "/admin/invites", func() obj { return obj{} })
	m.untilLimited(31, "POST", "/devices", func() obj { return obj{} })
	m.untilLimited(201, "POST", "/shares", func() obj { return obj{} })
}
