// Package web serves the embedded frontend and sets the security headers.
package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed all:dist
var embedded embed.FS

const contentSecurityPolicy = "default-src 'none'; " +
	"script-src 'self' 'wasm-unsafe-eval'; " +
	"worker-src 'self' blob:; " +
	"style-src 'self'; " +
	"img-src 'self' blob: data:; " +
	"media-src 'self' blob: data:; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"manifest-src 'self'; " +
	"frame-src 'none'; " +
	"frame-ancestors 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'"

const permissionsPolicy = "accelerometer=(), camera=(), display-capture=(), geolocation=(), gyroscope=(), " +
	"magnetometer=(), microphone=(), midi=(), payment=(), serial=(), usb=()"

const notBuilt = `<!doctype html>
<html lang="en"><meta charset="utf-8"><title>Pavilion</title>
<h1>Frontend not built</h1>
<p>This server binary was compiled without the web application. Build the frontend, then compile the server again.</p>
</html>
`

// The system MIME table varies between hosts, and nosniff makes a wrong type fatal.
var contentTypes = map[string]string{
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".jpg":         "image/jpeg",
	".js":          "text/javascript; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".mjs":         "text/javascript; charset=utf-8",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".ttf":         "font/ttf",
	".txt":         "text/plain; charset=utf-8",
	".wasm":        "application/wasm",
	".webmanifest": "application/manifest+json",
	".webp":        "image/webp",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
}

type asset struct {
	data        []byte
	etag        string
	contentType string
	// gzip returns the compressed file, or nil when that saves too little.
	gzip func() []byte
}

type handler map[string]asset

// Handler serves the embedded frontend.
func Handler() (http.Handler, error) {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		return nil, err
	}
	return newHandler(dist)
}

func newHandler(dist fs.FS) (handler, error) {
	h := handler{}
	err := fs.WalkDir(dist, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(dist, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		ctype := contentTypes[path.Ext(name)]
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		h["/"+name] = asset{data, `"` + hex.EncodeToString(sum[:16]) + `"`, ctype, sync.OnceValue(func() []byte { return compress(data) })}
		return nil
	})
	return h, err
}

func compress(data []byte) []byte {
	var out bytes.Buffer
	w, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	w.Write(data)
	w.Close()
	if out.Len() > len(data)*9/10 {
		return nil
	}
	return out.Bytes()
}

func acceptsGzip(r *http.Request) bool {
	return slices.ContainsFunc(strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ","), func(entry string) bool {
		name, params, _ := strings.Cut(entry, ";")
		q, hasQ := strings.CutPrefix(strings.TrimSpace(params), "q=")
		weight, err := strconv.ParseFloat(q, 64)
		return strings.EqualFold(strings.TrimSpace(name), "gzip") && (!hasQ || err == nil && weight > 0)
	})
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || name == "/api" || strings.HasPrefix(name, "/api/") {
		http.NotFound(w, r)
		return
	}
	file, ok := h[name]
	if !ok {
		isRoute := name == "/" || (!strings.HasPrefix(name, "/assets/") && strings.Contains(r.Header.Get("Accept"), "text/html"))
		if !isRoute {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		if file, ok = h["/index.html"]; !ok {
			w.Header().Set("Content-Type", contentTypes[".html"])
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(notBuilt))
			return
		}
		w.Header().Set("Vary", "Accept")
	}
	w.Header().Add("Vary", "Accept-Encoding")
	cache := "no-cache"
	if strings.HasPrefix(name, "/assets/") {
		cache = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("Content-Type", file.contentType)
	data, etag := file.data, file.etag
	// A range refers to the uncompressed file.
	if acceptsGzip(r) && r.Header.Get("Range") == "" {
		if small := file.gzip(); small != nil {
			data, etag = small, strings.TrimSuffix(etag, `"`)+`-gzip"`
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		}
	}
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// SecurityHeaders sets the browser security policy on every response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("Permissions-Policy", permissionsPolicy)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
