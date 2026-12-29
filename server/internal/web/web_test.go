package web

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const htmlAccept = "text/html,application/xhtml+xml,*/*;q=0.8"

func request(h http.Handler, method, path, accept string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Accept", accept)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestServing(t *testing.T) {
	h, err := newHandler(fstest.MapFS{
		"index.html":           {Data: []byte("<app>")},
		"sw.js":                {Data: []byte("sw")},
		"manifest.webmanifest": {Data: []byte("{}")},
		"assets/app-1.js":      {Data: []byte("js")},
		".gitkeep":             {},
	})
	if err != nil {
		t.Fatal(err)
	}
	const immutable = "public, max-age=31536000, immutable"
	for _, tc := range []struct {
		method, path, accept string
		status               int
		body, cache, ctype   string
	}{
		{"GET", "/", "*/*", 200, "<app>", "no-cache", "text/html"},
		{"GET", "/index.html", "*/*", 200, "<app>", "no-cache", "text/html"},
		{"GET", "/files/abc", htmlAccept, 200, "<app>", "no-cache", "text/html"},
		{"HEAD", "/files/abc", htmlAccept, 200, "", "no-cache", "text/html"},
		{"GET", "/sw.js", "*/*", 200, "sw", "no-cache", "text/javascript"},
		{"GET", "/manifest.webmanifest", "*/*", 200, "{}", "no-cache", "application/manifest+json"},
		{"GET", "/assets/app-1.js", "*/*", 200, "js", immutable, "text/javascript"},
		{"GET", "/assets/gone.js", htmlAccept, 404, "", "no-store", ""},
		{"GET", "/files/abc", "application/json", 404, "", "no-store", ""},
		{"POST", "/files/abc", htmlAccept, 404, "", "", ""},
		{"GET", "/api", htmlAccept, 404, "", "", ""},
		{"GET", "/api/v1/unknown", htmlAccept, 404, "", "", ""},
		{"GET", "/.gitkeep", "*/*", 404, "", "no-store", ""},
	} {
		w := request(h, tc.method, tc.path, tc.accept)
		if w.Code != tc.status {
			t.Errorf("%s %s = %d", tc.method, tc.path, w.Code)
			continue
		}
		if strings.Contains(w.Body.String(), "<app>") && tc.body != "<app>" {
			t.Errorf("%s %s served the application", tc.method, tc.path)
		}
		if tc.status == 200 && w.Body.String() != tc.body {
			t.Errorf("%s %s body = %q", tc.method, tc.path, w.Body)
		}
		if w.Header().Get("Cache-Control") != tc.cache || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.ctype) {
			t.Errorf("%s %s headers = %v", tc.method, tc.path, w.Header())
		}
	}

	etag := request(h, "GET", "/", "*/*").Header().Get("ETag")
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("If-None-Match", etag)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotModified {
		t.Errorf("revalidation = %d", w.Code)
	}
}

func TestNotBuilt(t *testing.T) {
	h, err := newHandler(fstest.MapFS{".gitkeep": {}})
	if err != nil {
		t.Fatal(err)
	}
	w := request(h, "GET", "/", htmlAccept)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "Frontend not built") {
		t.Fatalf("%d %q", w.Code, w.Body)
	}
}

func TestEmbeddedHandler(t *testing.T) {
	if _, err := Handler(); err != nil {
		t.Fatal(err)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := SecurityHeaders(http.NotFoundHandler())
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	want := map[string]string{
		"Content-Security-Policy": "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self' blob:; " +
			"style-src 'self'; img-src 'self' blob: data:; media-src 'self' blob: data:; font-src 'self'; " +
			"connect-src 'self'; manifest-src 'self'; frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
		"Referrer-Policy":           "no-referrer",
		"X-Content-Type-Options":    "nosniff",
		"Strict-Transport-Security": "",
	}
	for name, value := range want {
		if got := w.Header().Get(name); got != value {
			t.Errorf("%s = %q", name, got)
		}
	}
	if !strings.Contains(w.Header().Get("Permissions-Policy"), "camera=()") {
		t.Error("missing Permissions-Policy")
	}

	r.TLS = &tls.ConnectionState{}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("Strict-Transport-Security") == "" {
		t.Error("missing HSTS over TLS")
	}
}
