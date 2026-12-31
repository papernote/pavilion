package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

type fixture struct {
	router *Router
	logs   *bytes.Buffer
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	public, err := url.Parse("https://cloud.example")
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	return fixture{logs: logs, router: NewRouter(Options{
		PublicURL: public,
		Log:       slog.New(slog.NewTextHandler(logs, nil)),
		Web:       http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "web") }),
		Health:    func(context.Context) error { return nil },
	})}
}

func (f fixture) do(method, target, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://cloud.example"+target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.Handler().ServeHTTP(w, r)
	return w
}

func ok(w http.ResponseWriter, r *http.Request) error {
	return WriteJSON(w, 200, map[string]string{"id": r.PathValue("id")})
}

func mark(name string, trace *[]string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*trace = append(*trace, name)
			next.ServeHTTP(w, r)
		})
	}
}

func TestGroupsAreSeparate(t *testing.T) {
	f := newFixture(t)
	var trace []string
	f.router.Internal.Use(mark("internal", &trace))
	f.router.External.Use(mark("external", &trace))
	f.router.Internal.With(mark("admin", &trace)).Handle("GET", "/nodes/{id}", ok)
	f.router.External.Handle("GET", "/me", ok)

	for _, tc := range []struct {
		method, path string
		status       int
		trace        string
	}{
		{"GET", "/api/v1/nodes/7", 200, "internal,admin"},
		{"POST", "/api/v1/nodes/7", 404, "internal"},
		{"GET", "/api/v1/none", 404, "internal"},
		{"GET", "/api/v1/external/me", 200, "external"},
		{"GET", "/api/v1/external/nodes/7", 404, "external"},
		{"GET", "/api/v1/ext%65rnal/me", 200, "external"},
		{"GET", "/api/v2/me", 404, ""},
		{"GET", "/healthz", 200, ""},
		{"GET", "/files", 200, ""},
	} {
		trace = nil
		w := f.do(tc.method, tc.path, "")
		if w.Code != tc.status || strings.Join(trace, ",") != tc.trace {
			t.Errorf("%s %s = %d %v", tc.method, tc.path, w.Code, trace)
		}
		if tc.status == 404 && !strings.HasPrefix(w.Body.String(), `{"error":{"code":"not_found","message":`) {
			t.Errorf("%s body = %s", tc.path, w.Body)
		}
		if strings.HasPrefix(tc.path, "/api") && w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s may be cached", tc.path)
		}
		if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("X-Request-ID") == "" {
			t.Errorf("%s headers = %v", tc.path, w.Header())
		}
	}
}

func TestHostValidation(t *testing.T) {
	h := newFixture(t).router.Handler()
	for host, want := range map[string]int{
		"cloud.example": 200, "CLOUD.example:443": 200,
		"cloud.example:8443": 400, "evil.example": 400, "127.0.0.1": 400, "": 400,
	} {
		r := httptest.NewRequest("GET", "/files", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("host %q = %d", host, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/healthz", nil)
	r.Host = "127.0.0.1:8443"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != `{"status":"ok"}` {
		t.Errorf("health check by address = %d %s", w.Code, w.Body)
	}
}

func TestHealthFailureIsHidden(t *testing.T) {
	f := newFixture(t)
	f.router.opts.Health = func(context.Context) error { return errors.New("disk path /secret") }
	w := f.do("GET", "/healthz", "")
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if !strings.Contains(f.logs.String(), "disk path") {
		t.Fatal("cause was not logged")
	}
}

func TestDecodeJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
		Data Bytes  `json:"data"`
	}
	f := newFixture(t)
	var got payload
	f.router.Internal.Handle("POST", "/echo", func(w http.ResponseWriter, r *http.Request) error {
		got = payload{}
		if err := DecodeJSON(w, r, &got, 64); err != nil {
			return err
		}
		return WriteJSON(w, 200, got)
	})
	for body, want := range map[string]string{
		`{"name":"a","data":"_-8"}`: `{"name":"a","data":"_-8"}`,
		`{"nmae":"a"}`:              "bad_request",
		`{"Name":"a"}`:              "bad_request",
		`{"name":"a","name":"b"}`:   "bad_request",
		`{"name":"a"} {}`:           "bad_request",
		`{"name":1}`:                "bad_request",
		`{"data":"_-8="}`:           "bad_request",
		`{"data":"_-9"}`:            "bad_request",
		``:                          "bad_request",
		`{"name":"` + strings.Repeat("a", 100) + `"}`: "too_large",
	} {
		if w := f.do("POST", "/api/v1/echo", body); !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s -> %d %s", body, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("POST", "https://cloud.example/api/v1/echo", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	f.router.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Errorf("text/plain = %d", w.Code)
	}
}

func TestListsAreNeverNull(t *testing.T) {
	w := httptest.NewRecorder()
	if err := WriteJSON(w, 200, struct {
		Nodes []int `json:"nodes"`
	}{}); err != nil || w.Body.String() != `{"nodes":[]}` {
		t.Fatalf("%s %v", w.Body, err)
	}
}

func TestErrorsAndPanics(t *testing.T) {
	f := newFixture(t)
	f.router.Internal.Handle("GET", "/limited", func(http.ResponseWriter, *http.Request) error { return RateLimited(1500 * time.Millisecond) })
	f.router.Internal.Handle("GET", "/panic", func(http.ResponseWriter, *http.Request) error { panic("boom") })
	f.router.Internal.Handle("GET", "/late", func(w http.ResponseWriter, _ *http.Request) error {
		io.WriteString(w, "part")
		panic("boom")
	})
	if w := f.do("GET", "/api/v1/limited", ""); w.Code != 429 || w.Header().Get("Retry-After") != "2" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
	if w := f.do("GET", "/api/v1/panic", ""); w.Code != 500 || strings.Contains(w.Body.String(), "boom") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Error("a truncated response must abort the connection")
		}
	}()
	f.do("GET", "/api/v1/late", "")
}

func TestClientIPBehindProxy(t *testing.T) {
	f := newFixture(t)
	var got string
	f.router.Internal.Handle("GET", "/ip", func(w http.ResponseWriter, r *http.Request) error {
		got = ClientIP(r)
		return nil
	})
	for _, tc := range []struct {
		proxies, peer, want string
		header              []string
	}{
		{"", "172.30.0.200", "172.30.0.200", []string{"198.51.100.7"}},
		{"172.30.0.200/32", "172.30.0.200", "198.51.100.7", []string{"198.51.100.7"}},
		{"172.30.0.200/32", "203.0.113.9", "203.0.113.9", []string{"198.51.100.7"}},
		{"172.30.0.0/24", "172.30.0.200", "198.51.100.7", []string{"1.1.1.1", "2.2.2.2, 198.51.100.7"}},
		{"172.30.0.0/24", "172.30.0.200", "2001:db8::1", []string{"2001:db8::1"}},
		{"172.30.0.0/24", "172.30.0.200", "172.30.0.200", []string{"198.51.100.7, unknown"}},
		{"172.30.0.0/24", "172.30.0.200", "172.30.0.200", nil},
	} {
		f.router.opts.Proxies = netip.Prefix{}
		if tc.proxies != "" {
			f.router.opts.Proxies = netip.MustParsePrefix(tc.proxies)
		}
		r := httptest.NewRequest("GET", "https://cloud.example/api/v1/ip", nil)
		r.RemoteAddr = tc.peer + ":1000"
		r.Header["X-Forwarded-For"] = tc.header
		f.router.Handler().ServeHTTP(httptest.NewRecorder(), r)
		if got != tc.want {
			t.Errorf("%+v: client is %s", tc, got)
		}
	}
	if !strings.Contains(f.logs.String(), "ip=198.51.100.7") {
		t.Error("the log shows the proxy instead of the client")
	}
}

func TestLogsHoldNoSecrets(t *testing.T) {
	f := newFixture(t)
	var route string
	f.router.Internal.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			route = Route(r.Context())
		})
	})
	f.router.Internal.Handle("POST", "/nodes/{id}", ok)
	r := httptest.NewRequest("POST", "https://cloud.example/api/v1/nodes/7?q=SECRET1", strings.NewReader("SECRET2"))
	r.Header.Set("Authorization", "Bearer SECRET3")
	r.Header.Set("Cookie", "a=SECRET4")
	r.Header.Set("X-CSRF-Token", "SECRET5")
	f.router.Handler().ServeHTTP(httptest.NewRecorder(), r)
	logs := f.logs.String()
	if strings.Contains(logs, "SECRET") || !strings.Contains(logs, "path=/api/v1/nodes/7 status=200") {
		t.Fatalf("logs = %s", logs)
	}
	if route != "/api/v1/nodes/{id}" {
		t.Fatalf("route = %q", route)
	}
}

func TestRedirect(t *testing.T) {
	public, _ := url.Parse("https://cloud.example:8443")
	h := RedirectToHTTPS(public)
	for target, want := range map[string]string{
		"/a%2Fb?x=1":         "https://cloud.example:8443/a%2Fb?x=1",
		"//evil.example/x":   "https://cloud.example:8443//evil.example/x",
		"http://evil.test/x": "https://cloud.example:8443/x",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL, _ = url.ParseRequestURI(target)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("Location"); w.Code != 308 || got != want {
			t.Errorf("%s -> %d %s", target, w.Code, got)
		}
	}
}

type slowReader struct {
	parts int
	delay time.Duration
}

func (s *slowReader) Read(p []byte) (int, error) {
	if s.parts == 0 {
		return 0, io.EOF
	}
	s.parts--
	time.Sleep(s.delay)
	return copy(p, "chunk"), nil
}

func TestSlowTransferOutlivesDefaultDeadline(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		f := newFixture(t)
		read := func(w http.ResponseWriter, r *http.Request) error {
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}
		f.router.Internal.With(AllowSlowTransfer(time.Minute)).Handle("PUT", "/slow", read)
		f.router.Internal.Handle("PUT", "/normal", read)
		srv := httptest.NewUnstartedServer(f.router.Handler())
		srv.EnableHTTP2 = h2
		srv.Config.ReadTimeout = 300 * time.Millisecond
		srv.Config.WriteTimeout = 300 * time.Millisecond
		srv.StartTLS()
		for path, want := range map[string]bool{"/api/v1/slow": true, "/api/v1/normal": false} {
			r, _ := http.NewRequest("PUT", srv.URL+path, &slowReader{parts: 8, delay: 100 * time.Millisecond})
			r.Host = "cloud.example"
			resp, err := srv.Client().Do(r)
			if succeeded := err == nil && resp.StatusCode == 204; succeeded != want {
				t.Errorf("h2=%v %s: resp=%v err=%v", h2, path, resp, err)
			}
			if err == nil {
				resp.Body.Close()
			}
		}
		srv.Close()
	}
}
