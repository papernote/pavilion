package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/config"
	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

// adminEnv replaces session login with the principal in as, so tests cover only administration.
type adminEnv struct {
	t       *testing.T
	db      *database.DB
	deps    *Deps
	handler http.Handler
	tokens  *admin.Tokens
	logs    *bytes.Buffer
	as      identity.Principal
}

func hexID(n int) string { return fmt.Sprintf("%032x", n) }

func newAdminEnv(t *testing.T) *adminEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{BackupPath: filepath.Join(dir, "backups"), StoragePath: filepath.Join(dir, "objects")}
	db, err := database.Open(t.Context(), filepath.Join(dir, "p.db"), cfg.BackupPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := storage.New(cfg.StoragePath, filepath.Join(dir, "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	e := &adminEnv{t: t, db: db, tokens: admin.NewTokens(db), logs: &bytes.Buffer{}}
	log := slog.New(slog.NewTextHandler(e.logs, nil))
	e.deps = &Deps{Config: cfg, Log: log, DB: db, Store: store, Settings: admin.NewSettingsStore(db), Version: "test", Started: time.Now()}
	origin := &url.URL{Scheme: "https", Host: "cloud.example"}
	rt := NewRouter(Options{PublicURL: origin, Log: log, Web: http.NotFoundHandler(), Health: db.Ping})
	rt.Internal.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(identity.With(r.Context(), e.as)))
		})
	})
	registerAdmin(rt, e.deps, auth.New(auth.Options{DB: db, Settings: e.deps.Settings, Log: log, Origin: origin}))
	for _, s := range identity.AllScopes {
		rt.External.With(RequireDevice, RequireScope(s)).Handle("GET", "/probe/"+string(s)+"/{id}", ok)
	}
	e.handler = rt.Handler()
	e.addUser(1, "admin")
	e.as = e.signIn(1)
	e.as.Admin = true
	return e
}

func (e *adminEnv) signIn(n int) identity.Principal {
	e.t.Helper()
	session := fmt.Sprintf("s%d", n)
	p := identity.Principal{UserID: hexID(n), Username: fmt.Sprintf("user%d", n), SessionID: session, DeviceID: session}
	e.exec(`INSERT INTO devices (id, user_id, name, kind, public_key, envelope, created_at, last_seen_at)
		VALUES (?1, ?2, 'browser', 'web', x'', x'01', 0, 0)`, p.DeviceID, p.UserID)
	e.exec(`INSERT INTO sessions (id, token_hash, csrf_token, user_id, device_id, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES (?1, CAST(?1 AS BLOB), '', ?2, ?1, 0, 0, ?3, '', '')`, p.SessionID, p.UserID, time.Now().Add(time.Hour).UnixMilli())
	return p
}

func (e *adminEnv) exec(query string, args ...any) {
	e.t.Helper()
	if err := e.db.Write(context.Background(), func(tx *sql.Tx) error { _, err := tx.Exec(query, args...); return err }); err != nil {
		e.t.Fatal(err)
	}
}

func (e *adminEnv) addUser(n int, role string) {
	e.t.Helper()
	e.exec(`INSERT INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope, vault_recovery_envelope,
		account_public_key, account_private_envelope, created_at)
		VALUES (?, ?, ?, '{"alg":"argon2id"}', ?, x'01', x'02', x'03', x'04', x'05', 0)`, hexID(n), fmt.Sprintf("user%d", n), role, testAuthHash)
}

// Every user of adminEnv has this password; the hash is cheap to check.
var (
	testAuthKey  = bytes.Repeat([]byte{7}, 32)
	testAuthHash = fmt.Sprintf("$argon2id$v=%d$m=64,t=1,p=1$AAAAAAAAAAA$%s", argon2.Version,
		base64.RawStdEncoding.EncodeToString(argon2.IDKey(testAuthKey, make([]byte, 8), 1, 64, 1, 32)))
)

func (e *adminEnv) enable(on bool) {
	e.t.Helper()
	if w := e.do("PATCH", "/api/v1/admin/settings", fmt.Sprintf(`{"external_api_enabled":%t}`, on), ""); w.Code != 200 {
		e.t.Fatal(w.Body)
	}
}

func (e *adminEnv) token(scopes ...identity.Scope) (admin.Token, string) {
	e.t.Helper()
	tok, secret, err := e.tokens.Create(e.t.Context(), e.as, "cli", scopes, nil, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return tok, secret
}

func (e *adminEnv) do(method, path, body, bearer string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://cloud.example"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	e.handler.ServeHTTP(w, r)
	return w
}

func (e *adminEnv) expect(w *httptest.ResponseRecorder, status int, code string) {
	e.t.Helper()
	if w.Code != status || code != "" && !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
		e.t.Errorf("got %d %s, want %d %s", w.Code, w.Body, status, code)
	}
}

func deviceBody(id int) string {
	return fmt.Sprintf(`{"current_auth_key":"%s","vault_version":1,"device":{"id":"%s","name":"laptop","public_key":"%s","envelope":"%s"}}`,
		b64(testAuthKey), hexID(id), b64(testPublicKey()), hpke())
}

func TestExternalSwitch(t *testing.T) {
	e := newAdminEnv(t)
	_, secret := e.token()
	paths := []string{"/api/v1/external/me", "/api/v1/external/nothing/here", "/api/v1/external/"}
	disabled := func() {
		t.Helper()
		var bodies []string
		for _, p := range paths {
			for _, bearer := range []string{"", "garbage", secret} {
				w := e.do("GET", p, "", bearer)
				e.expect(w, 403, "external_api_disabled")
				w.Header().Del("X-Request-ID")
				bodies = append(bodies, fmt.Sprint(w.Header(), w.Body))
			}
		}
		for _, b := range bodies {
			if b != bodies[0] {
				t.Errorf("answers differ: %s / %s", b, bodies[0])
			}
		}
		e.expect(e.do("GET", "/api/v1/tokens", "", ""), 200, "")
	}
	disabled()
	e.enable(true)
	e.expect(e.do("GET", paths[0], "", secret), 200, "")
	e.expect(e.do("GET", paths[0], "", ""), 401, "unauthorized")
	e.expect(e.do("GET", paths[1], "", ""), 401, "unauthorized")
	e.expect(e.do("GET", paths[1], "", secret), 404, "not_found")
	e.enable(false)
	disabled()
}

func TestExternalFailsClosed(t *testing.T) {
	e := newAdminEnv(t)
	_, secret := e.token()
	e.exec(`INSERT INTO settings VALUES ('settings', 'broken')`)
	e.expect(e.do("GET", "/api/v1/external/me", "", secret), 500, "internal")
}

func TestExternalScopesAndDevice(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	probe := func(secret string, s identity.Scope) *httptest.ResponseRecorder {
		return e.do("GET", "/api/v1/external/probe/"+string(s)+"/7", "", secret)
	}
	all := identity.AllScopes
	for i, granted := range [][]identity.Scope{nil, all[:1], all[1:3], all} {
		tok, secret := e.token(granted...)
		if len(granted) > 0 {
			e.expect(probe(secret, granted[0]), 403, "device_required")
		}
		if w := e.do("GET", "/api/v1/external/me", "", secret); !strings.Contains(w.Body.String(), `"device":null,"vault":null`) {
			t.Errorf("without a device: %s", w.Body)
		}
		e.expect(e.do("POST", "/api/v1/external/devices", deviceBody(100+i), secret), 200, "")
		e.exec(`UPDATE devices SET envelope = x'06' WHERE id = ?`, hexID(100+i))
		if w := e.do("GET", "/api/v1/external/me", "", secret); !strings.Contains(w.Body.String(),
			`"vault":{"version":1,"device_envelope":"Bg","account_private_envelope":"BQ"}`) {
			t.Errorf("with a device: %s", w.Body)
		}
		for _, s := range all {
			if want := strings.Contains(fmt.Sprint(granted), string(s)); want {
				e.expect(probe(secret, s), 200, "")
			} else {
				e.expect(probe(secret, s), 403, "insufficient_scope")
			}
		}
		if err := e.tokens.Delete(t.Context(), e.as, tok.ID, "", ""); err != nil {
			t.Fatal(err)
		}
		e.expect(probe(secret, all[0]), 401, "unauthorized")
	}
}

func TestExternalCredentials(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	_, secret := e.token()
	send := func(set func(http.Header)) int {
		r := httptest.NewRequest("GET", "https://cloud.example/api/v1/external/me", nil)
		set(r.Header)
		w := httptest.NewRecorder()
		e.handler.ServeHTTP(w, r)
		return w.Code
	}
	for name, tc := range map[string]struct {
		want int
		set  func(http.Header)
	}{
		"lowercase scheme": {200, func(h http.Header) { h.Set("Authorization", "bearer "+secret) }},
		"cookie":           {401, func(h http.Header) { h.Set("Cookie", "__Host-pavilion_session="+secret) }},
		"basic":            {401, func(h http.Header) { h.Set("Authorization", "Basic "+secret) }},
		"two headers":      {401, func(h http.Header) { h["Authorization"] = []string{"Bearer " + secret, "Bearer " + secret} }},
		"trailing space":   {401, func(h http.Header) { h.Set("Authorization", "Bearer "+secret+" x") }},
	} {
		if got := send(tc.set); got != tc.want {
			t.Errorf("%s: %d", name, got)
		}
	}
	e.exec(`UPDATE users SET disabled = 1`)
	e.expect(e.do("GET", "/api/v1/external/me", "", secret), 401, "unauthorized")
}

func TestExternalDeviceNeedsPassword(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	_, secret := e.token()
	right := fmt.Sprintf(`{"current_auth_key":"%s"}`, b64(testAuthKey))
	wrong := strings.Replace(right, b64(testAuthKey), random32(), 1)
	w := e.do("POST", "/api/v1/external/vault/unlock", right, secret)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `{"version":1,"password_envelope":"Ag","account_private_envelope":"BQ"}`) {
		t.Errorf("unlock = %d %s", w.Code, w.Body)
	}
	e.expect(e.do("POST", "/api/v1/external/devices", strings.Replace(deviceBody(80), b64(testAuthKey), random32(), 1), secret), 403, "forbidden")
	e.expect(e.do("POST", "/api/v1/external/devices", strings.Replace(deviceBody(80), `"vault_version":1`, `"vault_version":2`, 1), secret), 409, "conflict")
	if w := e.do("GET", "/api/v1/external/me", "", secret); !strings.Contains(w.Body.String(), `"device":null`) {
		t.Errorf("me = %s", w.Body)
	}
	for range 11 {
		if w = e.do("POST", "/api/v1/external/vault/unlock", wrong, secret); w.Code != 403 {
			break
		}
	}
	e.expect(w, 429, "rate_limited")
	_, other := e.token()
	e.expect(e.do("POST", "/api/v1/external/vault/unlock", right, other), 200, "")
}

func TestTokenCannotAdoptDevice(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	_, first := e.token()
	_, second := e.token()
	body := deviceBody(50)
	e.expect(e.do("POST", "/api/v1/external/devices", body, first), 200, "")

	// Even an exact copy of a device must not bind another token to it.
	e.expect(e.do("POST", "/api/v1/external/devices", body, second), 409, "conflict")
	if w := e.do("GET", "/api/v1/external/me", "", second); !strings.Contains(w.Body.String(), `"device":null,"vault":null`) {
		t.Errorf("second token: %s", w.Body)
	}

	e.expect(e.do("POST", "/api/v1/external/devices", body, first), 200, "")
	e.expect(e.do("POST", "/api/v1/external/devices", strings.Replace(body, "laptop", "other", 1), first), 409, "conflict")
	e.expect(e.do("POST", "/api/v1/external/devices", deviceBody(51), first), 409, "conflict")
	e.expect(e.do("POST", "/api/v1/external/devices", strings.Replace(deviceBody(52), hexID(52), "../x", 1), second), 400, "bad_request")
}

func TestDeviceBindingRace(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	_, secret := e.token()
	codes := make([]int, 8)
	var wg sync.WaitGroup
	for i := range codes {
		body := deviceBody(60 + i)
		wg.Go(func() { codes[i] = e.do("POST", "/api/v1/external/devices", body, secret).Code })
	}
	wg.Wait()
	won := 0
	for _, c := range codes {
		if c == 200 {
			won++
		} else if c != 409 {
			t.Errorf("status %d", c)
		}
	}
	var n int
	if err := e.db.Read().QueryRow(`SELECT count(*) FROM devices WHERE kind = 'cli'`).Scan(&n); err != nil || won != 1 || n != 1 {
		t.Errorf("%d winners, %d devices, %v", won, n, err)
	}
}

func TestExternalRateLimit(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	_, secret := e.token()
	var limited *httptest.ResponseRecorder
	for range externalTokenBurst * 3 {
		if w := e.do("GET", "/api/v1/external/me", "", secret); w.Code == 429 {
			limited = w
			break
		}
	}
	if limited == nil || limited.Header().Get("Retry-After") == "" {
		t.Fatal("never limited")
	}
	_, other := e.token()
	e.expect(e.do("GET", "/api/v1/external/me", "", other), 200, "")
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	l := newExternalLimiter(0.001, 1)
	l.maxKeys = 100
	for i := range 1000 {
		l.allow(fmt.Sprint(i))
	}
	if len(l.buckets) > 100 {
		t.Errorf("%d keys", len(l.buckets))
	}
	if _, ok := l.allow("999"); ok {
		t.Error("the newest key was forgotten")
	}
	if externalIPKey("2001:db8::1") != externalIPKey("2001:db8::2") || externalIPKey("10.0.0.1") == externalIPKey("10.0.0.2") {
		t.Error("wrong address grouping")
	}
}

func TestExternalRequestsAreRecorded(t *testing.T) {
	e := newAdminEnv(t)
	tok, secret := e.token()
	e.do("GET", "/api/v1/external/me", "", secret)
	e.enable(true)
	e.do("GET", "/api/v1/external/me", "", secret)
	e.do("GET", "/api/v1/external/probe/files:read/private-id", "", "")
	e.do("BREW", "/api/v1/external/private-path", "", secret)
	if err := e.deps.Usage.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := e.do("GET", "/api/v1/admin/api-usage", "", "")
	var got admin.UsageSummary
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range got.Recent {
		lines = append(lines, fmt.Sprintf("%s %s %d %t", r.Method, r.Route, r.Status, r.TokenID != nil && *r.TokenID == tok.ID))
	}
	want := []string{"OTHER unmatched 404 true", "GET /api/v1/external/probe/files:read/{id} 401 false",
		"GET /api/v1/external/me 200 true", "GET /api/v1/external/me 403 false"}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Errorf("recorded %q", lines)
	}
}

func TestTokenSecretIsNeverStored(t *testing.T) {
	e := newAdminEnv(t)
	e.enable(true)
	w := e.do("POST", "/api/v1/tokens", `{"name":"cli"}`, "")
	var made struct {
		Token  admin.Token
		Secret string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil || w.Code != 200 || made.Token.Scopes == nil || len(made.Token.Scopes) != 0 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	e.do("GET", "/api/v1/external/me", "", made.Secret)
	e.do("GET", "/api/v1/external/me", "", made.Secret+"x")
	if err := e.deps.Usage.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	secret := strings.SplitN(made.Secret, "_", 3)[2]
	for _, p := range []string{"/tokens", "/admin/tokens", "/admin/events", "/admin/api-usage"} {
		if w := e.do("GET", "/api/v1"+p, "", ""); w.Code != 200 || strings.Contains(w.Body.String(), secret) {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Error("secret in the log")
	}
	backup, err := e.db.Backup(t.Context(), e.deps.Config.BackupPath, database.KindManual)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(e.deps.Config.BackupPath, backup.Name))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(secret)) || !bytes.Contains(raw, []byte(made.Token.ID)) {
		t.Error("database holds the secret or lacks the token")
	}
	e.expect(e.do("POST", "/api/v1/tokens", `{"name":"cli","scopes":["everything"]}`, ""), 400, "bad_request")
	owner := e.as
	e.addUser(2, "user")
	e.as = e.signIn(2)
	e.expect(e.do("DELETE", "/api/v1/tokens/"+made.Token.ID, "", ""), 404, "not_found")
	e.as = owner
	e.expect(e.do("DELETE", "/api/v1/tokens/"+made.Token.ID, "", ""), 204, "")
	e.expect(e.do("GET", "/api/v1/external/me", "", made.Secret), 401, "unauthorized")
}

func TestAdministration(t *testing.T) {
	e := newAdminEnv(t)
	e.addUser(2, "user")
	gets := []string{"status", "users", "invites", "settings", "tokens", "api-usage", "events", "backups"}
	granted := e.as
	for _, tc := range []struct {
		change func(*identity.Principal)
		code   string
	}{
		{func(p *identity.Principal) { p.Admin = false }, "forbidden"},
		{func(p *identity.Principal) { p.DeviceID = "" }, "device_required"},
		{func(p *identity.Principal) { p.SessionID, p.TokenID = "", "t" }, "forbidden"},
	} {
		tc.change(&e.as)
		for _, g := range gets {
			e.expect(e.do("GET", "/api/v1/admin/"+g, "", ""), 403, tc.code)
		}
		e.as = granted
	}
	for _, g := range gets {
		w := e.do("GET", "/api/v1/admin/"+g, "", "")
		e.expect(w, 200, "")
		for _, bad := range []string{"envelope", "hash", "argon2id"} {
			if strings.Contains(w.Body.String(), bad) {
				t.Errorf("%s exposes %s", g, bad)
			}
		}
	}

	e.expect(e.do("PATCH", "/api/v1/admin/users/"+hexID(1), `{"disabled":true}`, ""), 409, "conflict")
	e.expect(e.do("PATCH", "/api/v1/admin/users/"+hexID(1), `{"role":"user"}`, ""), 409, "conflict")
	e.expect(e.do("PATCH", "/api/v1/admin/users/"+hexID(9), `{"disabled":true}`, ""), 404, "not_found")
	for _, body := range []string{`{"role":"root"}`, `{"quota_bytes":-1}`, `{"username":"x"}`} {
		e.expect(e.do("PATCH", "/api/v1/admin/users/"+hexID(2), body, ""), 400, "bad_request")
	}
	w := e.do("PATCH", "/api/v1/admin/users/"+hexID(2), `{"disabled":true,"quota_bytes":5}`, "")
	if !strings.Contains(w.Body.String(), `"quota_bytes":5`) || !strings.Contains(w.Body.String(), `"disabled":true`) {
		t.Errorf("patched: %s", w.Body)
	}

	for _, body := range []string{`{"backup_keep":-1}`, `{"backup_keep":1001}`, `{"backup_interval_hours":8761}`, `{"max_link_ttl_days":3651}`,
		`{"max_file_bytes":-1}`, `{"trash_quota_percent":101}`, `{"default_quota_bytes":9007199254740992}`, `{"unknown":1}`, `{"registration_open":1}`,
		`{"registration_open":true,"backup_keep":-1}`} {
		e.expect(e.do("PATCH", "/api/v1/admin/settings", body, ""), 400, "bad_request")
	}
	if w := e.do("PATCH", "/api/v1/admin/settings", `{"max_link_ttl_days":9}`, ""); w.Body.String() !=
		`{"external_api_enabled":false,"registration_open":false,"public_links_enabled":true,"max_link_ttl_days":9,"default_quota_bytes":0,"max_file_bytes":0,"backup_interval_hours":24,"backup_keep":7,"trash_never_allowed":true,"trash_quota_percent":100}` {
		t.Errorf("settings: %s", w.Body)
	}

	var invite struct{ ID, Code string }
	w = e.do("POST", "/api/v1/admin/invites", `{}`, "")
	if err := errors.Join(json.Unmarshal(w.Body.Bytes(), &invite)); err != nil || invite.Code == "" {
		t.Fatalf("invite: %s", w.Body)
	}
	if w := e.do("GET", "/api/v1/admin/invites", "", ""); !strings.Contains(w.Body.String(), invite.ID) || strings.Contains(w.Body.String(), invite.Code) {
		t.Errorf("invites: %s", w.Body)
	}
	e.expect(e.do("POST", "/api/v1/admin/invites", `{"expires_at":1}`, ""), 400, "bad_request")
	e.expect(e.do("DELETE", "/api/v1/admin/invites/"+invite.ID, "", ""), 204, "")
	e.expect(e.do("DELETE", "/api/v1/admin/invites/"+invite.ID, "", ""), 404, "not_found")

	if w := e.do("POST", "/api/v1/admin/backups", "", ""); w.Code != 200 || strings.Count(w.Body.String(), `-manual.db`) != 1 {
		t.Errorf("backup: %d %s", w.Code, w.Body)
	}
	e.expect(e.do("GET", "/api/v1/admin/events?before=x", "", ""), 400, "bad_request")
}
