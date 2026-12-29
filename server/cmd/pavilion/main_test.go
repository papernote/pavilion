package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pavilion/server/internal/database"
)

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type testServer struct {
	dir      string
	addr     string
	redirect string
	env      []string
}

func freeAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func newInstance(t *testing.T) testServer {
	t.Helper()
	i := testServer{dir: t.TempDir(), addr: freeAddress(t), redirect: freeAddress(t)}
	i.env = []string{
		"PAVILION_LISTEN=" + i.addr,
		"PAVILION_PUBLIC_URL=https://" + i.addr,
		"PAVILION_HTTP_REDIRECT_LISTEN=" + i.redirect,
		"PAVILION_TLS_CERT=" + i.path("cert.pem"),
		"PAVILION_TLS_KEY=" + i.path("key.pem"),
		"PAVILION_DATABASE_PATH=" + i.path("db/pavilion.db"),
		"PAVILION_STORAGE_PATH=" + i.path("objects"),
		"PAVILION_UPLOADS_PATH=" + i.path("uploads"),
		"PAVILION_BACKUP_PATH=" + i.path("backups"),
		"PAVILION_LOG_PATH=" + i.path("logs/pavilion.log"),
	}
	return i
}

func (i testServer) path(name string) string { return filepath.Join(i.dir, name) }

func (i testServer) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out buffer
	err := command{i.env, strings.NewReader(""), &out, io.Discard}.run(t.Context(), args)
	return strings.TrimSpace(out.String()), err
}

func (i testServer) client(t *testing.T) *http.Client {
	t.Helper()
	pem, err := os.ReadFile(i.path("cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}, ForceAttemptHTTP2: true}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (i testServer) start(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var logs buffer
	done := make(chan error, 1)
	go func() { done <- command{i.env, strings.NewReader(""), io.Discard, &logs}.run(ctx, nil) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("server: %v", err)
			}
		})
	}
	t.Cleanup(stop)
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(logs.String(), "server started"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("server did not start:\n%s", logs.String())
		}
	}
	return stop
}

func TestServeOverTLS(t *testing.T) {
	i := newInstance(t)
	if _, err := i.run(t, "serve"); err == nil {
		t.Fatal("started without a certificate")
	}
	if _, err := i.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	i.start(t)
	client := i.client(t)

	resp, err := client.Get("https://" + i.addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != `{"status":"ok"}` || resp.ProtoMajor != 2 || resp.TLS.Version != tls.VersionTLS13 {
		t.Fatalf("%s %d %s", resp.Proto, resp.StatusCode, body)
	}
	if resp.Header.Get("Strict-Transport-Security") == "" {
		t.Error("missing HSTS")
	}

	resp, err = client.Get("http://" + i.redirect + "/files?a=b")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 308 || resp.Header.Get("Location") != "https://"+i.addr+"/files?a=b" {
		t.Errorf("redirect = %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	roots := client.Transport.(*http.Transport).TLSClientConfig.RootCAs
	conn, err := tls.Dial("tcp", i.addr, &tls.Config{RootCAs: roots, MaxVersion: tls.VersionTLS12})
	if err == nil {
		conn.Close()
		t.Fatal("accepted TLS 1.2")
	}
	if !strings.Contains(err.Error(), "protocol version") {
		t.Errorf("refused for another reason: %v", err)
	}
}

func setting(t *testing.T, i testServer, value string) string {
	t.Helper()
	db, err := database.Open(t.Context(), i.path("db/pavilion.db"), i.path("backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if value != "" {
		err := db.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT OR REPLACE INTO settings VALUES ('k', ?)", value)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var got string
	if err := db.Read().QueryRow("SELECT value FROM settings WHERE key = 'k'").Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRestartBackupRestore(t *testing.T) {
	i := newInstance(t)
	if _, err := i.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	stop := i.start(t)
	setting(t, i, "old")
	backup, err := i.run(t, "backup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.run(t, "restore", backup); err == nil {
		t.Fatal("restored under a running server")
	}
	stop()

	stop = i.start(t)
	if got := setting(t, i, ""); got != "old" {
		t.Fatalf("after restart: %q", got)
	}
	setting(t, i, "new")
	stop()

	out, err := i.run(t, "restore", backup)
	if err != nil || !strings.Contains(out, "previous database kept at") {
		t.Fatalf("%s %v", out, err)
	}
	i.start(t)
	if got := setting(t, i, ""); got != "old" {
		t.Fatalf("after restore: %q", got)
	}
}

func TestCommands(t *testing.T) {
	i := newInstance(t)
	if out, err := i.run(t, "version"); err != nil || !strings.HasPrefix(out, "pavilion-server ") {
		t.Fatalf("%q %v", out, err)
	}
	for _, args := range [][]string{{"nonsense"}, {"restore"}, {"backup"}, {"backup", "extra"}, {"--config", "/does/not/exist"}} {
		if _, err := i.run(t, args...); err == nil {
			t.Errorf("%v succeeded", args)
		}
	}
}
