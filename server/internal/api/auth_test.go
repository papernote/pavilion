package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/config"
	"pavilion/server/internal/database"
	"pavilion/server/internal/storage"
)

const testSetupToken = "setup-token"

type site struct {
	t        *testing.T
	db       *database.DB
	store    *storage.Store
	dir      string
	settings *admin.SettingsStore
	handler  http.Handler
	logs     *bytes.Buffer
}

func newSite(t *testing.T) *site {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Load("", []string{"PAVILION_PUBLIC_URL=https://cloud.example", "PAVILION_BACKUP_PATH=" + filepath.Join(dir, "backups")})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), filepath.Join(dir, "p.db"), cfg.BackupPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := storage.New(filepath.Join(dir, "objects"), filepath.Join(dir, "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, db: db, store: store, dir: dir, settings: admin.NewSettingsStore(db), logs: &bytes.Buffer{}}
	log := slog.New(slog.NewTextHandler(&lockedWriter{w: s.logs}, nil))
	rt := NewRouter(Options{PublicURL: cfg.Origin(), Log: log, Web: http.NotFoundHandler(), Health: db.Ping})
	Register(rt, &Deps{Config: cfg, Log: log, DB: db, Store: store, Settings: s.settings, SetupToken: testSetupToken,
		Version: "test", Started: time.Now()})
	s.handler = rt.Handler()
	return s
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (s *site) exec(query string, args ...any) {
	s.t.Helper()
	if err := s.db.Write(s.t.Context(), func(tx *sql.Tx) error { _, err := tx.Exec(query, args...); return err }); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) number(query string, args ...any) (n int64) {
	s.t.Helper()
	if err := s.db.Read().QueryRow(query, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func (s *site) openRegistration() {
	s.t.Helper()
	if _, err := s.settings.Update(s.t.Context(), func(x *admin.Settings) error { x.RegistrationOpen = true; return nil }); err != nil {
		s.t.Fatal(err)
	}
}

// webClient keeps cookies and the CSRF token like the web application does.
type webClient struct {
	s       *site
	ip      string
	cookies map[string]string
	csrf    string
	last    http.Header
}

func (s *site) browser() *webClient {
	return &webClient{s: s, ip: "192.0.2.1", cookies: map[string]string{}}
}

func (b *webClient) clone() *webClient {
	c := *b
	c.cookies = maps.Clone(b.cookies)
	return &c
}

// nodesLast encodes a rotation in the order that the server requires.
func nodesLast(body obj) []byte {
	fields := maps.Clone(body)
	delete(fields, "nodes")
	delete(fields, "shares")
	head, _ := json.Marshal(fields)
	out := head[:len(head)-1]
	for _, name := range []string{"shares", "nodes"} {
		if body[name] != nil {
			list, _ := json.Marshal(body[name])
			out = slices.Concat(out, []byte(`,"`+name+`":`), list)
		}
	}
	return append(out, '}')
}

func (b *webClient) request(method, path string, body any) *http.Request {
	raw, err := json.Marshal(body)
	if err != nil {
		b.s.t.Fatal(err)
	}
	if o, ok := body.(obj); ok && o["nodes"] != nil {
		raw = nodesLast(o)
	}
	r := httptest.NewRequest(method, "https://cloud.example/api/v1"+path, bytes.NewReader(raw))
	r.RemoteAddr = b.ip + ":1000"
	r.Header.Set("Content-Type", "application/json")
	if method != "GET" {
		r.Header.Set("Origin", "https://cloud.example")
		if b.csrf != "" {
			r.Header.Set("X-CSRF-Token", b.csrf)
		}
	}
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	return r
}

func (b *webClient) send(r *http.Request) (int, string) {
	w := httptest.NewRecorder()
	b.s.handler.ServeHTTP(w, r)
	b.last = w.Header()
	for _, c := range w.Result().Cookies() {
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
			b.s.t.Errorf("weak cookie %v", c)
		}
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return w.Code, w.Body.String()
}

func (b *webClient) want(status int, method, path string, body any) obj {
	b.s.t.Helper()
	code, text := b.send(b.request(method, path, body))
	if code != status {
		b.s.t.Fatalf("%s %s = %d %s, want %d", method, path, code, text, status)
	}
	var out obj
	if text != "" {
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			b.s.t.Fatal(err)
		}
	}
	if token, ok := out["csrf_token"].(string); ok {
		b.csrf = token
	}
	return out
}

func (b *webClient) wantCode(code, method, path string, body any) {
	b.s.t.Helper()
	if _, text := b.send(b.request(method, path, body)); !strings.Contains(text, `"code":"`+code+`"`) {
		b.s.t.Fatalf("%s %s = %s, want %s", method, path, text, code)
	}
}

func random32() string {
	b := make([]byte, 32)
	rand.Read(b)
	return b64(b)
}

func testKDF() obj {
	return obj{"alg": "argon2id", "m": 65536, "t": 3, "p": 1, "salt": random32()[:22-1] + "A"}
}

// person holds the secrets that a client would derive.
type person struct {
	*webClient
	id, name, authKey, recoveryAuth, deviceID string
	registration                              obj
}

func newDeviceBody() obj {
	return obj{"id": testID(), "name": "Laptop", "public_key": b64(testPublicKey()), "envelope": hpke()}
}

func (s *site) person(name string) *person {
	p := &person{webClient: s.browser(), id: testID(), name: name, authKey: random32(), recoveryAuth: random32()}
	device := newDeviceBody()
	p.deviceID = device["id"].(string)
	p.registration = obj{
		"user_id": p.id, "username": name, "kdf": testKDF(), "auth_key": p.authKey,
		"vault_password_envelope": symmetric(32), "vault_recovery_envelope": symmetric(32), "recovery_auth": p.recoveryAuth,
		"account_public_key": b64(testPublicKey()), "account_private_envelope": symmetric(138), "device": device,
	}
	return p
}

func (s *site) admin() *person {
	s.t.Helper()
	p := s.person("admin")
	p.registration["setup_token"] = testSetupToken
	p.want(200, "POST", "/auth/register", p.registration)
	return p
}

func (s *site) member(name string) *person {
	s.t.Helper()
	s.openRegistration()
	p := s.person(name)
	p.want(200, "POST", "/auth/register", p.registration)
	return p
}

func (p *person) credentials() obj { return obj{"username": p.name, "auth_key": p.authKey} }

// elsewhere signs in from a browser that has no cookies yet.
func (p *person) elsewhere() *webClient {
	p.s.t.Helper()
	b := p.s.browser()
	b.want(200, "POST", "/auth/login", p.credentials())
	return b
}

func (p *person) deviceAdded(d obj) obj {
	return obj{"current_auth_key": p.authKey, "vault_version": 1, "device": d}
}

// addDevice registers a browser of the person that has none yet.
func (p *person) addDevice(b *webClient) obj {
	p.s.t.Helper()
	d := newDeviceBody()
	b.want(200, "POST", "/devices", p.deviceAdded(d))
	return d
}

func (p *person) passwordChange(version int) obj {
	return obj{"current_auth_key": p.authKey, "vault_version": version, "kdf": testKDF(), "auth_key": random32(), "vault_password_envelope": symmetric(32)}
}

func (p *person) rotation(version int, nodes ...string) obj {
	list := []obj{}
	for _, id := range nodes {
		list = append(list, obj{"id": id, "key_envelope": symmetric(32)})
	}
	return obj{
		"current_auth_key": p.authKey, "from_version": version, "nodes": list, "device_envelope": hpke(), "kdf": testKDF(), "auth_key": random32(),
		"vault_password_envelope": symmetric(32), "vault_recovery_envelope": symmetric(32), "recovery_auth": random32(), "account_private_envelope": symmetric(138),
	}
}

func passwordCheck(body obj) string {
	envelope, _ := base64.RawURLEncoding.DecodeString(body["vault_password_envelope"].(string))
	hash := sha256.Sum256(envelope)
	return b64(slices.Concat(envelope[:14], hash[:]))
}

func recoveryFinish(token string, version int) obj {
	return obj{
		"recovery_token": token, "vault_version": version, "kdf": testKDF(), "auth_key": random32(), "vault_password_envelope": symmetric(32),
		"vault_recovery_envelope": symmetric(32), "recovery_auth": random32(), "device": newDeviceBody(),
	}
}

func TestRegistration(t *testing.T) {
	s := newSite(t)
	guest := s.browser()
	if st := guest.want(200, "GET", "/status", nil); st["initialized"] != false || st["version"] != "test" {
		t.Fatalf("status = %v", st)
	}
	p := s.person("Admin.1")
	p.wantCode("forbidden", "POST", "/auth/register", p.registration)
	p.registration["setup_token"] = "wrong"
	p.wantCode("forbidden", "POST", "/auth/register", p.registration)
	p.registration["setup_token"] = testSetupToken
	st := p.want(200, "POST", "/auth/register", p.registration)
	user, vault, device := st["user"].(obj), st["vault"].(obj), st["device"].(obj)
	if user["username"] != "admin.1" || user["role"] != "admin" || device["current"] != true ||
		vault["version"] != 1.0 || vault["password_envelope"] != "" || vault["password_check"] != passwordCheck(p.registration) ||
		vault["device_envelope"] != p.registration["device"].(obj)["envelope"] || vault["kdf"].(obj)["salt"] != p.registration["kdf"].(obj)["salt"] ||
		vault["account_private_envelope"] != p.registration["account_private_envelope"] || st["account_public_key"] != p.registration["account_public_key"] {
		t.Fatalf("session = %v", st)
	}

	late := s.person("admin.1")
	late.registration["setup_token"] = testSetupToken
	late.wantCode("forbidden", "POST", "/auth/register", late.registration)

	invite := func(code string, expires any) {
		hash := sha256.Sum256([]byte(code))
		s.exec(`INSERT INTO invites (id, code_hash, created_by, created_at, expires_at) VALUES (?, ?, ?, 0, ?)`, testID(), hash[:], p.id, expires)
	}
	invite("good", nil)
	invite("expired", time.Now().UnixMilli()-1)
	bob := s.person("bob")
	bob.registration["invite"] = "expired"
	bob.wantCode("forbidden", "POST", "/auth/register", bob.registration)
	bob.registration["invite"] = "good"
	bob.registration["username"] = "admin.1"
	bob.wantCode("conflict", "POST", "/auth/register", bob.registration)
	bob.registration["username"] = "no spaces"
	bob.wantCode("bad_request", "POST", "/auth/register", bob.registration)
	bob.registration["username"] = "bob"
	if st := bob.want(200, "POST", "/auth/register", bob.registration); st["user"].(obj)["role"] != "user" {
		t.Fatalf("role = %v", st["user"])
	}
	eve := s.person("eve")
	eve.registration["invite"] = "good"
	eve.wantCode("forbidden", "POST", "/auth/register", eve.registration)

	s.openRegistration()
	for field, value := range map[string]any{
		"user_id": "x", "auth_key": "AA", "recovery_auth": "AA", "vault_password_envelope": symmetric(31), "vault_recovery_envelope": hpke(),
		"account_public_key": b64(make([]byte, 65)), "account_private_envelope": symmetric(0), "extra": 1,
		"kdf":    obj{"alg": "argon2id", "m": 1024, "t": 3, "p": 1, "salt": testKDF()["salt"]},
		"device": obj{"id": testID(), "name": "", "public_key": b64(testPublicKey()), "envelope": hpke()},
	} {
		bad := maps.Clone(eve.registration)
		bad[field] = value
		eve.wantCode("bad_request", "POST", "/auth/register", bad)
	}
}

func TestConcurrentFirstRegistration(t *testing.T) {
	s := newSite(t)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		p := s.person("user" + string(rune('a'+i)))
		p.registration["setup_token"] = testSetupToken
		r := p.request("POST", "/auth/register", p.registration)
		wg.Go(func() {
			w := httptest.NewRecorder()
			s.handler.ServeHTTP(w, r)
			codes[i] = w.Code
		})
	}
	wg.Wait()
	slices.Sort(codes)
	if codes[0] != 200 || codes[1] != 403 || s.number(`SELECT count(*) FROM users`) != 1 {
		t.Fatalf("codes = %v", codes)
	}
}

func TestRepeatedRegistration(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	lost := s.browser()
	if st := lost.want(200, "POST", "/auth/register", p.registration); st["vault"] == nil {
		t.Fatal("a repetition must return a session with a device")
	}
	lost.want(200, "GET", "/vault/keys", nil)
	p.wantCode("device_required", "GET", "/vault/keys", nil)

	attacker := s.browser()
	for _, field := range []string{"recovery_auth", "auth_key"} {
		changed := maps.Clone(p.registration)
		changed[field] = random32()
		attacker.wantCode("forbidden", "POST", "/auth/register", changed)
	}
	if n := s.number(`SELECT count(*) FROM users`); n != 1 {
		t.Fatalf("%d users", n)
	}
}

func TestOriginAndCSRF(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	for name, change := range map[string]func(*http.Request){
		"no origin":      func(r *http.Request) { r.Header.Del("Origin") },
		"null origin":    func(r *http.Request) { r.Header.Set("Origin", "null") },
		"other origin":   func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"other scheme":   func(r *http.Request) { r.Header.Set("Origin", "http://cloud.example") },
		"other port":     func(r *http.Request) { r.Header.Set("Origin", "https://cloud.example:8443") },
		"no token":       func(r *http.Request) { r.Header.Del("X-CSRF-Token") },
		"wrong token":    func(r *http.Request) { r.Header.Set("X-CSRF-Token", "wrong") },
		"unmatched path": func(r *http.Request) { r.URL.Path = "/api/v1/none"; r.Header.Del("X-CSRF-Token") },
	} {
		r := p.request("POST", "/auth/logout", nil)
		change(r)
		if code, text := p.send(r); code != 403 || !strings.Contains(text, `"csrf"`) {
			t.Errorf("%s = %d %s", name, code, text)
		}
	}
	guest := s.browser()
	r := guest.request("POST", "/auth/login", p.credentials())
	r.Header.Del("Origin")
	if code, _ := guest.send(r); code != 403 {
		t.Errorf("login without origin = %d", code)
	}
	r = guest.request("GET", "/session", nil)
	r.Header.Set("Authorization", "Bearer "+p.cookies[sessionCookie])
	if code, _ := guest.send(r); code != 401 {
		t.Errorf("bearer = %d", code)
	}
	p.want(200, "GET", "/session", nil)
}

var sessionRoutes = []string{
	"POST /auth/logout", "GET /session", "GET /account/sessions", "DELETE /account/sessions/x", "GET /account/events", "GET /account/passkeys",
	"GET /account/totp", "GET /devices", "POST /devices", "POST /vault/unlock",
}

var deviceRoutes = []string{
	"POST /account/password", "POST /account/recovery", "POST /account/passkeys/begin", "POST /account/passkeys/finish", "DELETE /account/passkeys/x",
	"POST /account/totp/enable", "POST /account/totp/disable",
	"GET /vault/keys", "POST /vault/rotate", "DELETE /devices/x", "GET /nodes?parent=root", "GET /shares", "GET /tokens",
}

func TestAccessLevels(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	guest, unregistered := s.browser(), p.elsewhere()
	for _, route := range slices.Concat(sessionRoutes, deviceRoutes) {
		method, path, _ := strings.Cut(route, " ")
		guest.wantCode("unauthorized", method, path, obj{})
	}
	for _, route := range deviceRoutes {
		method, path, _ := strings.Cut(route, " ")
		unregistered.wantCode("device_required", method, path, obj{})
	}
	unregistered.wantCode("device_required", "GET", "/admin/users", nil)
	s.exec(`UPDATE users SET role = 'user'`)
	p.wantCode("forbidden", "GET", "/admin/users", nil)
}

func TestVaultNeedsPasswordOrDevice(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	b := s.browser()
	vault := b.want(200, "POST", "/auth/login", p.credentials())["vault"].(obj)
	if vault["password_envelope"] != p.registration["vault_password_envelope"] || vault["device_envelope"] != "" {
		t.Fatalf("vault after the login = %v", vault)
	}
	secrets := []any{p.registration["vault_password_envelope"], p.registration["vault_recovery_envelope"],
		p.registration["account_private_envelope"], p.registration["device"].(obj)["envelope"]}
	for _, path := range []string{"/session", "/devices", "/account/sessions", "/account/events", "/account/passkeys", "/account/totp"} {
		_, text := b.send(b.request("GET", path, nil))
		for _, secret := range secrets {
			if strings.Contains(text, secret.(string)) {
				t.Errorf("%s leaks an envelope", path)
			}
		}
	}
	b.wantCode("forbidden", "POST", "/vault/unlock", obj{"current_auth_key": random32()})
	if code, text := p.send(p.request("GET", "/session", nil)); code != 200 || strings.Contains(text, secrets[0].(string)) {
		t.Errorf("session of a registered browser = %d %s", code, text)
	}
	proven := p.want(200, "POST", "/vault/unlock", obj{"current_auth_key": p.authKey})["vault"].(obj)
	if proven["password_envelope"] != secrets[0] || proven["password_check"] != passwordCheck(p.registration) {
		t.Errorf("vault of a registered browser = %v", proven)
	}
	again := b.want(200, "POST", "/vault/unlock", obj{"current_auth_key": p.authKey})
	if !maps.EqualFunc(vault, again["vault"].(obj), func(a, b any) bool { return fmt.Sprint(a) == fmt.Sprint(b) }) || again["device"] != nil {
		t.Fatalf("unlock = %v", again)
	}
}

func TestDeviceRegistration(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	b := p.elsewhere()
	d := newDeviceBody()
	for code, change := range map[string]func(obj){
		"forbidden":   func(body obj) { body["current_auth_key"] = random32() },
		"conflict":    func(body obj) { body["vault_version"] = 2 },
		"bad_request": func(body obj) { body["device"] = obj{"id": d["id"], "name": "x", "public_key": d["public_key"]} },
	} {
		body := p.deviceAdded(d)
		change(body)
		b.wantCode(code, "POST", "/devices", body)
	}
	st := b.want(200, "POST", "/devices", p.deviceAdded(d))
	if st["vault"].(obj)["device_envelope"] != d["envelope"] || st["device"].(obj)["id"] != d["id"] || st["device"].(obj)["current"] != true {
		t.Fatalf("session = %v", st)
	}
	b.want(200, "GET", "/vault/keys", nil)
	b.want(204, "POST", "/auth/logout", nil)
	b.wantCode("unauthorized", "GET", "/session", nil)
	b.csrf = ""
	if st := b.want(200, "POST", "/auth/login", p.credentials()); st["device"].(obj)["id"] != d["id"] {
		t.Fatal("a known browser must keep its device after signing in again")
	}

	list := p.want(200, "GET", "/devices", nil)["devices"].([]any)
	if len(list) != 2 || list[0].(obj)["current"] != true || list[1].(obj)["current"] != false {
		t.Fatalf("devices = %v", list)
	}
}

func TestPasswordCannotTakeOverDevice(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	second := p.elsewhere()
	d := p.addDevice(second)
	thief := p.elsewhere()
	thief.wantCode("conflict", "POST", "/devices", p.deviceAdded(d))
	thief.wantCode("conflict", "POST", "/devices", p.deviceAdded(p.registration["device"].(obj)))

	name := deviceCookiePrefix + p.id
	_, secret, _ := strings.Cut(p.cookies[name], ".")
	_, secondSecret, _ := strings.Cut(second.cookies[name], ".")
	for _, forged := range []string{p.deviceID, p.deviceID + ".", p.deviceID + ".x", p.deviceID + "." + secondSecret, d["id"].(string) + "." + secret, "." + secret} {
		thief.cookies[name] = forged
		if st := thief.want(200, "GET", "/session", nil); st["device"] != nil || st["vault"] != nil {
			t.Errorf("forged cookie %q was accepted", forged)
		}
		thief.wantCode("device_required", "GET", "/vault/keys", nil)
	}
	thief.cookies[name] = p.cookies[name]
	thief.wantCode("device_required", "GET", "/vault/keys", nil)
	noCookie := p.clone()
	delete(noCookie.cookies, name)
	noCookie.wantCode("device_required", "GET", "/vault/keys", nil)
}

func TestDeviceRemoval(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	other := s.member("other")
	b := p.elsewhere()
	b.wantCode("device_required", "DELETE", "/devices/"+p.deviceID, nil)
	id := p.addDevice(b)["id"].(string)
	other.wantCode("not_found", "DELETE", "/devices/"+id, nil)
	b.want(204, "DELETE", "/devices/"+id, nil)
	b.wantCode("unauthorized", "GET", "/session", nil)

	b = p.elsewhere()
	id = p.addDevice(b)["id"].(string)
	s.exec(`INSERT INTO api_tokens (id, user_id, device_id, name, secret_hash, created_at) VALUES ('t', ?, ?, 'cli', x'00', 0)`, p.id, id)
	p.want(204, "DELETE", "/devices/"+id, nil)
	b.wantCode("unauthorized", "GET", "/session", nil)
	if s.number(`SELECT count(*) FROM api_tokens`) != 0 {
		t.Error("the bound token survived")
	}
}

func TestPasswordChange(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	second := p.elsewhere()
	p.addDevice(second)

	wrong := p.passwordChange(1)
	wrong["current_auth_key"] = random32()
	p.wantCode("forbidden", "POST", "/account/password", wrong)
	p.wantCode("conflict", "POST", "/account/password", p.passwordChange(2))
	change := p.passwordChange(1)
	p.want(204, "POST", "/account/password", change)

	if st := p.want(200, "GET", "/session", nil); st["vault"].(obj)["password_check"] != passwordCheck(change) {
		t.Fatalf("vault = %v", st["vault"])
	}
	second.wantCode("unauthorized", "GET", "/session", nil)
	if list := p.want(200, "GET", "/devices", nil)["devices"].([]any); len(list) != 2 {
		t.Fatalf("devices = %v", list)
	}
	s.browser().wantCode("unauthorized", "POST", "/auth/login", p.credentials())
	p.authKey = change["auth_key"].(string)
	p.elsewhere()
	kdf := s.browser().want(200, "POST", "/auth/prelogin", obj{"username": "ADMIN"})["kdf"].(obj)
	if kdf["salt"] != change["kdf"].(obj)["salt"] {
		t.Fatalf("kdf = %v", kdf)
	}
}

func TestRecoveryKeyChange(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	guest := s.browser()
	token := guest.want(200, "POST", "/auth/recovery/start", obj{"username": p.name, "recovery_auth": p.recoveryAuth})["recovery_token"].(string)
	change := obj{"current_auth_key": random32(), "vault_version": 1, "vault_recovery_envelope": symmetric(32), "recovery_auth": random32()}
	p.wantCode("forbidden", "POST", "/account/recovery", change)
	change["current_auth_key"] = p.authKey
	change["vault_version"] = 3
	p.wantCode("conflict", "POST", "/account/recovery", change)
	change["vault_version"] = 1
	p.want(204, "POST", "/account/recovery", change)
	guest.wantCode("unauthorized", "POST", "/auth/recovery/finish", recoveryFinish(token, 1))
	guest.wantCode("unauthorized", "POST", "/auth/recovery/start", obj{"username": p.name, "recovery_auth": p.recoveryAuth})
	got := guest.want(200, "POST", "/auth/recovery/start", obj{"username": p.name, "recovery_auth": change["recovery_auth"]})
	if got["vault_recovery_envelope"] != change["vault_recovery_envelope"] {
		t.Fatalf("start = %v", got)
	}
}

func TestAccountRecovery(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	bystander := s.member("bystander")
	s.exec(`INSERT INTO passkeys (id, user_id, name, credential, created_at) VALUES ('k', ?, 'key', '{}', 0)`, p.id)
	s.exec(`INSERT INTO api_tokens (id, user_id, name, secret_hash, created_at) VALUES ('t', ?, 'cli', x'00', 0)`, p.id)

	guest := s.browser()
	start := obj{"username": "Admin", "recovery_auth": p.recoveryAuth}
	got := guest.want(200, "POST", "/auth/recovery/start", start)
	if got["user_id"] != p.id || got["vault_version"] != 1.0 || got["vault_recovery_envelope"] != p.registration["vault_recovery_envelope"] ||
		got["account_public_key"] != p.registration["account_public_key"] || got["account_private_envelope"] != p.registration["account_private_envelope"] {
		t.Fatalf("start = %v", got)
	}
	token := got["recovery_token"].(string)
	guest.wantCode("unauthorized", "POST", "/auth/recovery/finish", recoveryFinish("wrong", 1))
	guest.wantCode("conflict", "POST", "/auth/recovery/finish", recoveryFinish(token, 2))
	finish := recoveryFinish(token, 1)
	st := guest.want(200, "POST", "/auth/recovery/finish", finish)
	if st["device"].(obj)["id"] != finish["device"].(obj)["id"] || st["vault"].(obj)["password_check"] != passwordCheck(finish) {
		t.Fatalf("session = %v", st)
	}
	s.browser().wantCode("unauthorized", "POST", "/auth/recovery/finish", recoveryFinish(token, 1))
	p.wantCode("unauthorized", "GET", "/session", nil)
	s.browser().wantCode("unauthorized", "POST", "/auth/login", p.credentials())
	s.browser().wantCode("unauthorized", "POST", "/auth/recovery/start", start)
	if n := s.number(`SELECT (SELECT count(*) FROM passkeys) + (SELECT count(*) FROM api_tokens)`); n != 0 {
		t.Errorf("%d credentials survived", n)
	}
	if n := s.number(`SELECT count(*) FROM devices WHERE user_id = ?`, p.id); n != 1 {
		t.Errorf("%d devices", n)
	}
	bystander.want(200, "GET", "/vault/keys", nil)

	expired := s.browser()
	token = expired.want(200, "POST", "/auth/recovery/start", obj{"username": "admin", "recovery_auth": finish["recovery_auth"]})["recovery_token"].(string)
	s.exec(`UPDATE recovery_tokens SET expires_at = ?`, time.Now().UnixMilli())
	expired.wantCode("unauthorized", "POST", "/auth/recovery/finish", recoveryFinish(token, 1))
}

func TestVaultRotation(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	other := s.member("other")
	node := func(owner *person, trashed any) string {
		id := testID()
		s.exec(`INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at, trashed_at) VALUES (?, ?, 'folder', x'01', x'01', 0, 0, ?)`,
			id, owner.id, trashed)
		return id
	}
	a, trashed, foreign := node(p, nil), node(p, 1), node(other, nil)
	second := p.elsewhere()
	d := p.addDevice(second)
	s.exec(`INSERT INTO api_tokens (id, user_id, device_id, name, secret_hash, created_at) VALUES ('t', ?, ?, 'cli', x'00', 0)`, p.id, d["id"])
	withoutDevice := p.elsewhere()
	s.exec(`INSERT INTO api_tokens (id, user_id, name, secret_hash, created_at) VALUES ('unclaimed', ?, 'cli', x'00', 0)`, p.id)

	if keys := p.want(200, "GET", "/vault/keys", nil); keys["version"] != 1.0 || len(keys["nodes"].([]any)) != 2 {
		t.Fatalf("keys = %v", keys)
	}
	for name, nodes := range map[string][]string{"missing": {a}, "none": nil, "foreign": {a, foreign}, "extra": {a, trashed, foreign}, "unknown": {a, testID()}} {
		if code, _ := p.send(p.request("POST", "/vault/rotate", p.rotation(1, nodes...))); code != 409 {
			t.Errorf("%s nodes = %d", name, code)
		}
	}
	p.wantCode("bad_request", "POST", "/vault/rotate", p.rotation(1, a, a))
	p.wantCode("conflict", "POST", "/vault/rotate", p.rotation(2, a, trashed))
	wrong := p.rotation(1, a, trashed)
	wrong["current_auth_key"] = random32()
	p.wantCode("forbidden", "POST", "/vault/rotate", wrong)
	if n := s.number(`SELECT count(*) FROM nodes WHERE key_envelope <> x'01'`) + s.number(`SELECT count(*) FROM users WHERE vault_version <> 1`); n != 0 {
		t.Fatal("a failed rotation left changes")
	}

	rotation := p.rotation(1, a, trashed)
	p.want(204, "POST", "/vault/rotate", rotation)
	vault := p.want(200, "GET", "/session", nil)["vault"].(obj)
	if vault["version"] != 2.0 || vault["device_envelope"] != rotation["device_envelope"] || vault["password_check"] != passwordCheck(rotation) ||
		vault["account_private_envelope"] != rotation["account_private_envelope"] {
		t.Fatalf("vault = %v", vault)
	}
	second.wantCode("unauthorized", "GET", "/session", nil)
	withoutDevice.wantCode("unauthorized", "GET", "/session", nil)
	if n := s.number(`SELECT count(*) FROM devices WHERE user_id = ?`, p.id) + s.number(`SELECT count(*) FROM api_tokens`); n != 1 {
		t.Errorf("%d devices and tokens are left", n)
	}
	p.wantCode("forbidden", "POST", "/vault/rotate", rotation)
	p.authKey = rotation["auth_key"].(string)
	p.wantCode("conflict", "POST", "/vault/rotate", p.rotation(1, a, trashed))
	second = p.elsewhere()
	second.wantCode("conflict", "POST", "/devices", p.deviceAdded(d))
	second.want(200, "POST", "/devices", obj{"current_auth_key": p.authKey, "vault_version": 2, "device": d})
	s.browser().want(200, "POST", "/auth/recovery/start", obj{"username": p.name, "recovery_auth": rotation["recovery_auth"]})
	other.want(200, "GET", "/vault/keys", nil)
}

func TestConcurrentRotation(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		r := p.request("POST", "/vault/rotate", p.rotation(1))
		wg.Go(func() {
			w := httptest.NewRecorder()
			s.handler.ServeHTTP(w, r)
			codes[i] = w.Code
		})
	}
	wg.Wait()
	succeeded := 0
	for _, code := range codes {
		if code == 204 {
			succeeded++
		}
	}
	if succeeded != 1 || s.number(`SELECT vault_version FROM users`) != 2 {
		t.Fatalf("codes = %v", codes)
	}
}

func TestSessions(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	other := s.member("other")
	b := p.elsewhere()
	list := p.want(200, "GET", "/account/sessions", nil)["sessions"].([]any)
	var second string
	for _, x := range list {
		if x.(obj)["current"] == false {
			second = x.(obj)["id"].(string)
		}
	}
	if len(list) != 2 || second == "" {
		t.Fatalf("sessions = %v", list)
	}
	other.wantCode("not_found", "DELETE", "/account/sessions/"+second, nil)
	p.want(204, "DELETE", "/account/sessions/"+second, nil)
	b.wantCode("unauthorized", "GET", "/session", nil)

	b = p.elsewhere()
	old := b.clone()
	b.want(200, "POST", "/auth/login", p.credentials())
	old.wantCode("unauthorized", "GET", "/session", nil)

	hour := time.Hour.Milliseconds()
	now := time.Now().UnixMilli()
	for name, change := range map[string]string{"idle": `UPDATE sessions SET last_seen_at = ?`, "absolute": `UPDATE sessions SET expires_at = ?`} {
		b := p.elsewhere()
		at := now - 1
		if name == "idle" {
			at = now - 7*24*hour
		}
		s.exec(change+` WHERE id NOT IN (SELECT id FROM sessions WHERE device_id IS NOT NULL)`, at)
		b.wantCode("unauthorized", "GET", "/session", nil)
	}
	if err := auth.Cleanup(t.Context(), s.db); err != nil {
		t.Fatal(err)
	}
	if n := s.number(`SELECT count(*) FROM sessions WHERE user_id = ?`, p.id); n != 1 {
		t.Errorf("%d sessions after cleanup", n)
	}

	s.exec(`UPDATE sessions SET last_seen_at = ?`, now-hour)
	p.want(200, "GET", "/session", nil)
	seen := s.number(`SELECT last_seen_at FROM sessions WHERE user_id = ?`, p.id)
	if seen < now {
		t.Error("last_seen_at was not updated")
	}
	p.want(200, "GET", "/session", nil)
	if s.number(`SELECT last_seen_at FROM sessions WHERE user_id = ?`, p.id) != seen {
		t.Error("last_seen_at is written on every request")
	}
	s.exec(`UPDATE users SET disabled = 1 WHERE id = ?`, p.id)
	p.wantCode("unauthorized", "GET", "/session", nil)
}

func TestEnumeration(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	disabled := s.member("disabled")
	s.exec(`UPDATE users SET disabled = 1 WHERE username = 'disabled'`)
	answers := map[string]bool{}
	for _, attempt := range []obj{
		{"username": "nobody", "auth_key": random32()},
		{"username": "not a valid name!", "auth_key": random32()},
		{"username": p.name, "auth_key": random32()},
		disabled.credentials(),
	} {
		code, text := s.browser().send(s.browser().request("POST", "/auth/login", attempt))
		answers[text] = true
		if code != 401 {
			t.Errorf("login %v = %d", attempt["username"], code)
		}
		recovery := obj{"username": attempt["username"], "recovery_auth": random32()}
		if attempt["username"] == "disabled" {
			recovery["recovery_auth"] = disabled.recoveryAuth
		}
		code, text = s.browser().send(s.browser().request("POST", "/auth/recovery/start", recovery))
		answers[text] = true
		if code != 401 {
			t.Errorf("recovery %v = %d", attempt["username"], code)
		}
	}
	if len(answers) != 1 {
		t.Errorf("answers differ: %v", answers)
	}

	fake := s.browser().want(200, "POST", "/auth/prelogin", obj{"username": "NoBody"})["kdf"].(obj)
	if again := s.browser().want(200, "POST", "/auth/prelogin", obj{"username": "nobody"})["kdf"].(obj); !maps.Equal(fake, again) {
		t.Errorf("fake parameters change: %v %v", fake, again)
	}
	var stored string
	if err := s.db.Read().QueryRow(`SELECT value FROM settings WHERE key = 'prelogin_secret'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	secret, _ := hex.DecodeString(stored)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("nobody"))
	real := s.browser().want(200, "POST", "/auth/prelogin", obj{"username": p.name})["kdf"].(obj)
	if fake["salt"] != b64(mac.Sum(nil)[:16]) || real["salt"] != p.registration["kdf"].(obj)["salt"] {
		t.Errorf("salts = %v %v", fake, real)
	}
	fake["salt"], real["salt"] = nil, nil
	if !maps.Equal(fake, real) {
		t.Errorf("parameters differ: %v %v", fake, real)
	}
}

func (b *webClient) untilLimited(limit int, method, path string, body func() obj) {
	b.s.t.Helper()
	for range limit {
		code, _ := b.send(b.request(method, path, body()))
		if code == 429 {
			if b.last.Get("Retry-After") == "" {
				b.s.t.Errorf("%s has no Retry-After", path)
			}
			return
		}
	}
	b.s.t.Errorf("%s %s is not limited after %d requests", method, path, limit)
}

func TestRateLimits(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	unregistered := p.elsewhere()
	attack := func() obj { return obj{"username": p.name, "auth_key": random32()} }
	attacker := s.browser()
	attacker.ip = "198.51.100.1"
	attacker.untilLimited(6, "POST", "/auth/login", attack)
	elsewhere := s.browser()
	elsewhere.ip = "198.51.100.2"
	elsewhere.wantCode("rate_limited", "POST", "/auth/login", attack())
	known := p.clone()
	known.want(200, "POST", "/auth/login", p.credentials())

	limited := func(ip string) *webClient {
		b := s.browser()
		b.ip = ip
		return b
	}
	limited("203.0.113.1").untilLimited(31, "POST", "/auth/login", func() obj { return obj{"username": testID(), "auth_key": random32()} })
	limited("203.0.113.2").untilLimited(61, "POST", "/auth/prelogin", func() obj { return obj{"username": testID()} })
	limited("203.0.113.3").untilLimited(6, "POST", "/auth/recovery/start", func() obj { return obj{"username": p.name, "recovery_auth": random32()} })
	s.openRegistration()
	for range 20 {
		limited("203.0.113.4").want(200, "POST", "/auth/register", s.person("eve-"+testID()[:8]).registration)
	}
	limited("203.0.113.4").wantCode("rate_limited", "POST", "/auth/register", s.person("eve").registration)
	limited("203.0.113.5").untilLimited(31, "POST", "/auth/passkey/begin", func() obj { return obj{} })
	limited("203.0.113.6").untilLimited(21, "POST", "/auth/passkey/finish", func() obj { return obj{"challenge_id": "x", "credential": obj{}} })
	limited("203.0.113.7").untilLimited(21, "POST", "/auth/recovery/finish", func() obj { return recoveryFinish("x", 1) })

	known.untilLimited(11, "POST", "/account/password", func() obj {
		c := p.passwordChange(1)
		c["current_auth_key"] = random32()
		return c
	})
	unregistered.untilLimited(11, "POST", "/vault/unlock", func() obj { return obj{"current_auth_key": random32()} })
	known.untilLimited(21, "GET", "/users/lookup?username=nobody", func() obj { return nil })
}

func TestEventsHoldNoSecrets(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	other := s.member("other")
	change := p.passwordChange(1)
	p.want(204, "POST", "/account/password", change)
	s.browser().wantCode("unauthorized", "POST", "/auth/login", p.credentials())
	s.browser().wantCode("unauthorized", "POST", "/auth/login", obj{"username": "typed-password", "auth_key": random32()})
	events := p.want(200, "GET", "/account/events", nil)["events"].([]any)
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, e.(obj)["type"].(string))
	}
	if want := []string{"login_failed", "password_changed", "device_registered", "register"}; !slices.Equal(kinds, want) {
		t.Errorf("events = %v", kinds)
	}
	if n := len(other.want(200, "GET", "/account/events", nil)["events"].([]any)); n != 2 {
		t.Errorf("other user sees %d events", n)
	}
	rows, err := s.db.Read().Query(`SELECT type || detail FROM events`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stored := s.logs.String()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		stored += line
	}
	for _, secret := range []string{testSetupToken, p.authKey, p.recoveryAuth, change["auth_key"].(string), "typed-password", p.csrf, p.cookies[sessionCookie]} {
		if strings.Contains(stored, secret) {
			t.Errorf("%q was recorded", secret)
		}
	}
}

func TestPasskeysNeedDomain(t *testing.T) {
	s := newSite(t)
	public, _ := url.Parse("https://192.0.2.10:8443")
	service := auth.New(auth.Options{DB: s.db, Settings: s.settings, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Origin: public})
	if _, _, err := service.BeginPasskeyLogin("192.0.2.1"); err != auth.ErrNoPasskeys {
		t.Fatalf("err = %v", err)
	}
}

func decode64(t *testing.T, s any) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s.(string))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
