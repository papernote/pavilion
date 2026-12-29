package app

import (
	"bytes"
	"context"
	"encoding/pem"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// env is one computer with its own configuration directory.
type env struct {
	t      *testing.T
	home   string
	config string
	vars   map[string]string
	slept  []time.Duration
	// sleeping guards slept, because chunks are sent in parallel.
	sleeping sync.Mutex
	// foldCase imitates a case-insensitive filesystem.
	foldCase bool
	// onSleep runs whenever the client waits.
	onSleep func()
	all     strings.Builder
}

func newEnv(t *testing.T) *env {
	home := t.TempDir()
	config := filepath.Join(home, "config", "pavilion")
	return &env{t: t, home: home, config: config, vars: map[string]string{"PAVILION_CONFIG_DIR": config}}
}

type output struct {
	code        int
	out, errOut string
}

func (e *env) runContext(ctx context.Context, stdin io.Reader, args ...string) output {
	e.t.Helper()
	var out, errOut syncBuffer
	a := &App{
		Version: "test", Stdin: stdin, Stdout: &out, Stderr: &errOut, FoldCase: e.foldCase,
		Getenv: func(k string) string { return e.vars[k] },
		Sleep: func(ctx context.Context, d time.Duration) error {
			e.sleeping.Lock()
			defer e.sleeping.Unlock()
			e.slept = append(e.slept, d)
			if e.onSleep != nil {
				e.onSleep()
			}
			return ctx.Err()
		},
	}
	code := a.Run(ctx, args)
	e.all.WriteString(out.String() + errOut.String())
	return output{code, out.String(), errOut.String()}
}

func (e *env) run(args ...string) output {
	e.t.Helper()
	return e.runContext(context.Background(), strings.NewReader(""), args...)
}

func (e *env) expect(code int, args ...string) output {
	e.t.Helper()
	got := e.run(args...)
	if got.code != code {
		e.t.Fatalf("pavilion %s: exit code %d, want %d\n%s%s", strings.Join(args, " "), got.code, code, got.out, got.errOut)
	}
	return got
}

func (e *env) ok(args ...string) output {
	e.t.Helper()
	return e.expect(ExitOK, args...)
}

func (e *env) path(name string) string { return filepath.Join(e.home, filepath.FromSlash(name)) }

func (e *env) write(name, content string) string {
	e.t.Helper()
	path := e.path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return path
}

func (e *env) read(name string) string {
	e.t.Helper()
	b, err := os.ReadFile(e.path(name))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

// tree lists a local folder like fakeServer.tree, without the local trash.
func (e *env) tree(name string) map[string]string {
	out := map[string]string{}
	top := e.path(name)
	filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			e.t.Fatal(err)
		}
		rel := filepath.ToSlash(must(filepath.Rel(top, path)))
		switch {
		case rel == ".":
		case d.IsDir() && strings.HasPrefix(d.Name(), ".pavilion-"):
			return fs.SkipDir
		case d.IsDir():
			out[rel+"/"] = ""
		case d.Type().IsRegular():
			out[rel] = string(must(os.ReadFile(path)))
		}
		return nil
	})
	return out
}

func (e *env) caFile(f *fakeServer) string {
	block := &pem.Block{Type: "CERTIFICATE", Bytes: f.Certificate().Raw}
	return e.write("ca.pem", string(pem.EncodeToMemory(block)))
}

func (e *env) login(f *fakeServer) {
	e.t.Helper()
	e.vars["PAVILION_TOKEN"], e.vars["PAVILION_PASSWORD"] = f.token, testPassword
	e.ok("login", "--ca-file", e.caFile(f), f.URL)
	delete(e.vars, "PAVILION_TOKEN")
	delete(e.vars, "PAVILION_PASSWORD")
	f.requests = nil
}

func setup(t *testing.T) (*env, *fakeServer) {
	f, e := newFakeServer(t), newEnv(t)
	e.login(f)
	t.Cleanup(func() {
		secret := strings.SplitN(f.token, "_", 3)[2]
		if strings.Contains(e.all.String(), secret) {
			t.Error("the API token was printed")
		}
		if strings.Contains(e.all.String(), strings.TrimSpace(testPassword)) {
			t.Error("the password was printed")
		}
	})
	return e, f
}

func wantTree(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
}

// failTimes answers the first n matching requests with an error.
func (f *fakeServer) failTimes(n int, method, part string, status int, code string, header http.Header) {
	f.before = func(w http.ResponseWriter, r *http.Request) bool {
		if n == 0 || r.Method != method || !strings.Contains(r.URL.Path, part) {
			return false
		}
		n--
		maps.Copy(w.Header(), header)
		writeFakeError(w, fakeError{status, code})
		return true
	}
}

// dropAfter cuts the connection after the first matching request took effect.
func (f *fakeServer) dropAfter(method, part string) {
	done := false
	f.after = func(r *http.Request) bool {
		if done || r.Method != method || !strings.Contains(r.URL.Path, part) {
			return false
		}
		done = true
		return true
	}
}
