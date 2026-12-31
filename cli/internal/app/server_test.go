package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

const serverPackage = "pavilion/server/cmd/pavilion"

// realServer is the server binary with a registered administrator, driven like the web application.
type realServer struct {
	t      *testing.T
	url    string
	ca     string
	csrf   string
	client *http.Client
	// serve prepares the server process, which stop and start replace.
	serve func() *exec.Cmd
	stop  func()
	*owner
}

func build(t *testing.T, pkg string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "pavilion")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, pkg).CombinedOutput(); err != nil {
		t.Fatalf("building %s: %v\n%s", pkg, err, out)
	}
	return bin
}

// freeAddress picks a port below the usual dynamic range, which stays free while the server restarts.
func freeAddress() string {
	for {
		if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", 20000+rand.IntN(10000))); err == nil {
			defer l.Close()
			return l.Addr().String()
		}
	}
}

func startRealServer(t *testing.T, bin string) *realServer {
	dir, address := t.TempDir(), freeAddress()
	s := &realServer{t: t, url: "https://" + address, ca: filepath.Join(dir, "cert.pem"), owner: newOwner()}
	env := append(os.Environ(),
		"PAVILION_LISTEN="+address, "PAVILION_PUBLIC_URL="+s.url,
		"PAVILION_TLS_CERT="+s.ca, "PAVILION_TLS_KEY="+filepath.Join(dir, "key.pem"),
		"PAVILION_DATABASE_PATH="+filepath.Join(dir, "db", "pavilion.db"), "PAVILION_STORAGE_PATH="+filepath.Join(dir, "objects"),
		"PAVILION_UPLOADS_PATH="+filepath.Join(dir, "uploads"), "PAVILION_BACKUP_PATH="+filepath.Join(dir, "backups"),
		"PAVILION_LOG_PATH="+filepath.Join(dir, "logs", "pavilion.log"),
	)
	command := func(args ...string) *exec.Cmd {
		c := exec.Command(bin, args...)
		c.Dir, c.Env = dir, env
		return c
	}
	if out, err := command("cert").CombinedOutput(); err != nil {
		t.Fatalf("creating a certificate: %v\n%s", err, out)
	}
	r, w := io.Pipe()
	s.serve = func() *exec.Cmd {
		c := command("serve")
		c.Stdout, c.Stderr = w, w
		return c
	}
	setup := make(chan string, 1)
	go func() {
		pattern := regexp.MustCompile(`^    (\S+)$`)
		for lines := bufio.NewScanner(r); lines.Scan(); {
			if m := pattern.FindStringSubmatch(lines.Text()); m != nil {
				select {
				case setup <- m[1]:
				default:
				}
			}
		}
	}()

	s.client = newBrowser(s.ca)
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.stop()
		w.Close()
	})
	select {
	case token := <-setup:
		s.register("alice", token)
	case <-time.After(30 * time.Second):
		t.Fatal("the server printed no setup token")
	}
	return s
}

// start runs the server until stop kills it, and returns once it answers.
func (s *realServer) start() error {
	c := s.serve()
	if err := c.Start(); err != nil {
		return err
	}
	s.stop = func() {
		c.Process.Kill()
		c.Wait()
		s.client.CloseIdleConnections()
	}
	return s.awaitReady()
}

func newBrowser(ca string) *http.Client {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(must(os.ReadFile(ca)))
	return &http.Client{
		Jar:       must(cookiejar.New(nil)),
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
	}
}

func (s *realServer) awaitReady() error {
	s.client.CloseIdleConnections()
	for range 600 {
		if res, err := s.client.Get(s.url + "/healthz"); err == nil {
			res.Body.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("the server does not answer")
}

// request sends one request of the web application.
func (s *realServer) request(method, path string, body []byte, header http.Header) ([]byte, error) {
	req, err := http.NewRequest(method, s.url+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", s.url)
	req.Header.Set("X-CSRF-Token", s.csrf)
	maps.Copy(req.Header, header)
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode > 299 {
		var e struct{ Error struct{ Code string } }
		json.Unmarshal(out, &e)
		return nil, &api.Error{Status: res.StatusCode, Code: e.Error.Code, Message: fmt.Sprintf("%s %s: %s", method, path, out)}
	}
	return out, nil
}

// try waits while the server limits requests.
func (s *realServer) try(method, path string, in, out any) error {
	body, raw := in.([]byte)
	header := http.Header{}
	if raw {
		sum := sha256.Sum256(body)
		header.Set("Content-Type", "application/octet-stream")
		header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
	} else {
		body = must(json.Marshal(in))
	}
	var answer []byte
	err := error(nil)
	for range 600 {
		if answer, err = s.request(method, path, body, header); !api.IsCode(err, "rate_limited") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil || out == nil {
		return err
	}
	if b, ok := out.(*[]byte); ok {
		*b = answer
		return nil
	}
	return json.Unmarshal(answer, out)
}

func (s *realServer) call(method, path string, in, out any) {
	s.t.Helper()
	if err := s.try(method, path, in, out); err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
}

func (s *realServer) register(name, setupToken string) {
	browser, deviceID := must(crypto.NewPrivateKey()), crypto.NewID()
	recovery := crypto.NewRecoveryKey()
	recoveryAuth := crypto.RecoveryAuth(recovery)
	authKey := crypto.AuthKey(testMaster())
	device := api.Device{ID: deviceID, PublicKey: browser.Public().Bytes()}
	var session struct {
		CSRF string `json:"csrf_token"`
	}
	s.call("POST", "/auth/register", map[string]any{
		"user_id": s.userID, "username": name, "setup_token": setupToken,
		"kdf":                      testKDF,
		"auth_key":                 api.Bytes(authKey[:]),
		"vault_password_envelope":  api.Bytes(s.passwordEnvelope()),
		"vault_recovery_envelope":  api.Bytes(must(crypto.SealKey(crypto.RecoveryWrapKey(recovery), crypto.VaultKeyRecoveryContext(s.userID, 1), s.vault))),
		"recovery_auth":            api.Bytes(recoveryAuth[:]),
		"account_public_key":       api.Bytes(s.account.Public().Bytes()),
		"account_private_envelope": api.Bytes(s.accountEnvelope()),
		"device":                   map[string]any{"id": deviceID, "name": "browser", "public_key": device.PublicKey, "envelope": api.Bytes(s.sealFor(device))},
	}, &session)
	s.csrf = session.CSRF
}

func (s *realServer) enableAPI(on bool) {
	s.t.Helper()
	s.call("PATCH", "/admin/settings", map[string]any{"external_api_enabled": on}, nil)
}

func (s *realServer) token(scopes ...string) (id, secret string) {
	s.t.Helper()
	var out struct {
		Token  struct{ ID string }
		Secret string
	}
	s.call("POST", "/tokens", map[string]any{"name": "cli", "scopes": scopes}, &out)
	return out.Token.ID, out.Secret
}

func (s *realServer) login(t *testing.T, scopes ...string) (*env, string) {
	t.Helper()
	return s.loginAt(t, s.url, s.ca, scopes...)
}

func (s *realServer) loginAt(t *testing.T, url, ca string, scopes ...string) (*env, string) {
	t.Helper()
	e := newEnv(t)
	id, secret := s.token(scopes...)
	got := e.runContext(context.Background(), strings.NewReader(secret+"\n"+testPassword+"\n"), "login", "--token-stdin", "--password-stdin", "--ca-file", ca, url)
	if got.code != ExitOK {
		t.Fatalf("login: %d %s", got.code, got.errOut)
	}
	return e, id
}

func TestRealServer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the server")
	}
	s := startRealServer(t, build(t, serverPackage))

	early := newEnv(t)
	_, secret := s.token(allScopes...)
	early.vars["PAVILION_TOKEN"] = secret
	if got := early.expect(ExitAccess, "login", "--ca-file", s.ca, s.url); !strings.Contains(got.errOut, "administrator must enable") {
		t.Fatal(got.errOut)
	}
	s.enableAPI(true)
	e, tokenID := s.login(t, allScopes...)

	files := map[string]string{"src/": "", "src/big": pattern(chunk + 7), "src/empty": "", "src/deep/": "", "src/deep/ż": "x"}
	for name, content := range files {
		if !strings.HasSuffix(name, "/") {
			e.write(name, content)
		}
	}
	e.ok("status")
	e.ok("mkdir", "-p", "/backup/today")
	e.ok("upload", "-r", e.path("src"), "/backup/today")
	mkdirLocal(e, "dst")
	e.ok("download", "-r", "/backup/today/src", e.path("dst"))
	wantTree(t, "download", e.tree("dst"), files)

	e.write("src/empty", "no longer")
	e.ok("upload", "--overwrite", e.path("src/empty"), "/backup/today/src")
	e.ok("rename", "/backup/today/src/empty", "/moved")
	e.ok("download", "/moved", e.path("moved"))
	if e.read("moved") != "no longer" {
		t.Fatal("wrong content")
	}
	e.ok("rm", "/moved")
	e.expect(ExitNotFound, "download", "/moved", e.path("again"))
	e.ok("mkdir", "/doomed")
	e.ok("rm", "-r", "--permanent", "--yes", "/doomed")

	first, second := mkdirLocal(e, "one"), mkdirLocal(e, "two")
	e.write("one/a/f", "1")
	e.write("one/g", "g")
	e.write("one/h", "h")
	e.ok("mkdir", "/sync")
	e.ok("sync", first, "/sync")
	e.ok("sync", second, "/sync")
	if err := os.Rename(e.path("two/a/f"), e.path("two/renamed")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(e.path("two/a")); err != nil {
		t.Fatal(err)
	}
	e.write("two/g", "changed")
	var before, after struct{ Nodes []api.Node }
	s.call("GET", "/nodes?view=trash", nil, &before)
	e.ok("sync", second, "/sync")
	s.call("GET", "/nodes?view=trash", nil, &after)
	files1, files2 := 0, 0
	for _, n := range before.Nodes {
		if n.Kind == "file" {
			files1++
		}
	}
	for _, n := range after.Nodes {
		if n.Kind == "file" {
			files2++
		}
	}
	if files2 != files1+1 {
		t.Fatalf("the replaced version is not in the trash: %d files before, %d after", files1, files2)
	}
	e.ok("sync", first, "/sync")
	want := map[string]string{"renamed": "1", "g": "changed", "h": "h"}
	wantTree(t, "first copy", e.tree("one"), want)
	wantTree(t, "second copy", e.tree("two"), want)
	if got := e.ok("sync", first, "/sync"); !strings.HasPrefix(got.out, "0 change(s)") {
		t.Fatal(got.out)
	}

	many := map[string]string{}
	for i := range 200 {
		name := fmt.Sprintf("f%03d", i)
		many[name] = name
		e.write("many/"+name, name)
	}
	e.ok("mkdir", "/many")
	// Other requests with the same token use up the burst until the client has to wait for real.
	owned := &App{Getenv: func(k string) string { return e.vars[k] }}
	bearer := http.Header{"Authorization": {"Bearer " + must(must(owned.openStore()).LoadCredentials()).Token}}
	burn := func() error { _, err := s.request("GET", "/external/me", nil, bearer); return err }
	waited := make(chan struct{})
	stop := sync.OnceFunc(func() { close(waited) })
	defer stop()
	for range 8 {
		go func() {
			for {
				select {
				case <-waited:
					return
				default:
					burn()
				}
			}
		}()
	}
	err := burn()
	for ; err == nil; err = burn() {
	}
	if !api.IsCode(err, "rate_limited") {
		t.Fatal(err)
	}
	e.slept = nil
	e.onSleep = func() { stop(); time.Sleep(e.slept[len(e.slept)-1]) }
	e.ok("sync", e.path("many"), "/many")
	e.ok("download", "-r", "/many", e.path("copy"))
	wantTree(t, "many files", e.tree("copy"), many)
	if len(e.slept) == 0 {
		t.Fatal("the rate limit was not reached")
	}
	e.onSleep = nil

	reader, _ := s.login(t, "files:read")
	reader.ok("ls", "/backup")
	reader.expect(ExitAccess, "mkdir", "/x")
	// The client checks scopes itself, so the server's own check needs a direct request.
	a := &App{Getenv: func(k string) string { return reader.vars[k] }}
	c := must(a.client(must(must(a.openStore()).LoadCredentials())))
	if err := c.Trash(context.Background(), crypto.NewID()); !api.IsCode(err, "insufficient_scope") {
		t.Fatalf("got %v", err)
	}

	s.enableAPI(false)
	if got := e.expect(ExitAccess, "ls"); !strings.Contains(got.errOut, "external_api_disabled") {
		t.Fatal(got.errOut)
	}
	s.enableAPI(true)
	e.ok("ls")
	s.call("DELETE", "/tokens/"+tokenID, nil, nil)
	if got := e.expect(ExitAccess, "ls"); !strings.Contains(got.errOut, "unauthorized") {
		t.Fatal(got.errOut)
	}
}
