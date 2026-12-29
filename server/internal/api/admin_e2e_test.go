package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/config"
	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/storage"
)

type browserReply struct {
	status int
	body   []byte
}

// browser signs in through the real session middleware.
type browser struct {
	t       *testing.T
	handler http.Handler
	cookies map[string]string
	csrf    string
	userID  string
}

func (b *browser) send(method, path string, body obj, header http.Header) browserReply {
	b.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}
	r := httptest.NewRequest(method, "https://cloud.example"+path, strings.NewReader(string(raw)))
	r.Header = header.Clone()
	if r.Header == nil {
		r.Header = http.Header{}
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://cloud.example")
	r.Header.Set("X-CSRF-Token", b.csrf)
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	b.handler.ServeHTTP(w, r)
	res := w.Result()
	for _, c := range res.Cookies() {
		b.cookies[c.Name] = c.Value
	}
	out, _ := io.ReadAll(res.Body)
	return browserReply{status: res.StatusCode, body: out}
}

func (b *browser) want(status int, method, path string, body obj) obj {
	b.t.Helper()
	r := b.send(method, path, body, nil)
	if r.status != status {
		b.t.Fatalf("%s %s = %d %s, want %d", method, path, r.status, r.body, status)
	}
	var out obj
	json.Unmarshal(r.body, &out)
	return out
}

func signUp(t *testing.T, h http.Handler, username string, credential obj) *browser {
	t.Helper()
	b := &browser{t: t, handler: h, cookies: map[string]string{}, userID: testID()}
	body := obj{
		"user_id": b.userID, "username": username, "auth_key": b64(make([]byte, 32)), "recovery_auth": b64(make([]byte, 32)),
		"kdf":                     obj{"alg": "argon2id", "m": 65536, "t": 3, "p": 1, "salt": b64(make([]byte, 16))},
		"vault_password_envelope": symmetric(32), "vault_recovery_envelope": symmetric(32),
		"account_public_key": b64(testPublicKey()), "account_private_envelope": symmetric(138),
		"device": obj{"id": testID(), "name": "browser", "public_key": b64(testPublicKey()), "envelope": hpke()},
	}
	for k, v := range credential {
		body[k] = v
	}
	b.csrf = b.want(200, "POST", "/api/v1/auth/register", body)["csrf_token"].(string)
	return b
}

func TestAdministrationWithRealSessions(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load("", []string{"PAVILION_PUBLIC_URL=https://cloud.example", "PAVILION_BACKUP_PATH=" + filepath.Join(dir, "backups"),
		"PAVILION_STORAGE_PATH=" + filepath.Join(dir, "objects")})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), filepath.Join(dir, "p.db"), cfg.BackupPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := storage.New(cfg.StoragePath, filepath.Join(dir, "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	rt := NewRouter(Options{PublicURL: cfg.Origin(), Log: log, Web: http.NotFoundHandler(), Health: db.Ping})
	Register(rt, &Deps{Config: cfg, Log: log, DB: db, Store: store, Settings: admin.NewSettingsStore(db), Started: time.Now(), SetupToken: "setup"})
	h := rt.Handler()

	root := signUp(t, h, "root", obj{"setup_token": "setup"})
	invite := root.want(200, "POST", "/api/v1/admin/invites", obj{})
	user := signUp(t, h, "guest", obj{"invite": invite["code"]})
	if used := root.want(200, "GET", "/api/v1/admin/invites", nil)["invites"].([]any)[0].(obj)["used_by"]; used != "guest" {
		t.Errorf("used_by = %v", used)
	}
	user.want(403, "GET", "/api/v1/admin/users", nil)

	root.want(200, "PATCH", "/api/v1/admin/settings", obj{"external_api_enabled": true})
	secret := user.want(200, "POST", "/api/v1/tokens", obj{"name": "cli", "scopes": []identity.Scope{identity.FilesRead}})["secret"].(string)
	bearer := http.Header{"Authorization": {"Bearer " + secret}}
	anonymous := &browser{t: t, handler: h, cookies: map[string]string{}}
	if r := anonymous.send("GET", "/api/v1/external/me", nil, bearer); r.status != 200 {
		t.Errorf("token: %d %s", r.status, r.body)
	}
	if r := anonymous.send("GET", "/api/v1/session", nil, bearer); r.status != 401 {
		t.Errorf("token on the internal API: %d", r.status)
	}
	if r := root.send("GET", "/api/v1/external/me", nil, nil); r.status != 401 {
		t.Errorf("session on the external API: %d", r.status)
	}

	path := "/api/v1/admin/users/" + user.userID
	root.want(200, "PATCH", path, obj{"role": "admin"})
	user.want(200, "GET", "/api/v1/admin/users", nil)
	root.want(200, "PATCH", path, obj{"role": "user"})
	user.want(403, "GET", "/api/v1/admin/users", nil)
	root.want(200, "PATCH", path, obj{"disabled": true})
	user.want(401, "GET", "/api/v1/session", nil)
	if r := anonymous.send("GET", "/api/v1/external/me", nil, bearer); r.status != 401 {
		t.Errorf("token of a disabled user: %d", r.status)
	}
}
