package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strings"
	"time"
)

type Middleware func(http.Handler) http.Handler

type contextKey struct{}

// requestInfo is shared by pointer so outer middleware can see the route chosen further in.
type requestInfo struct {
	id    string
	route string
}

func info(ctx context.Context) *requestInfo {
	if i, ok := ctx.Value(contextKey{}).(*requestInfo); ok {
		return i
	}
	return &requestInfo{}
}

// RequestID returns the ID that is also sent as X-Request-ID.
func RequestID(ctx context.Context) string { return info(ctx).id }

// Route returns the matched path pattern, or "" when no route matched.
func Route(ctx context.Context) string { return info(ctx).route }

// ClientIP returns the peer address, or the one that a trusted proxy reported.
func ClientIP(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	return ap.Addr().Unmap().WithZone("").String()
}

// trustProxies uses only the last X-Forwarded-For entry, because clients can forge the ones before it.
func trustProxies(proxies netip.Prefix) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if peer, err := netip.ParseAddr(ClientIP(r)); err == nil && proxies.Contains(peer) {
				header := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
				last := header[strings.LastIndex(header, ",")+1:]
				if client, err := netip.ParseAddr(strings.TrimSpace(last)); err == nil {
					r = r.WithContext(r.Context())
					r.RemoteAddr = netip.AddrPortFrom(client, 0).String()
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

type StatusWriter struct {
	http.ResponseWriter
	status int
}

func NewStatusWriter(w http.ResponseWriter) *StatusWriter {
	return &StatusWriter{ResponseWriter: w}
}

func (w *StatusWriter) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *StatusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the connection.
func (w *StatusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Status returns the sent status, or 0 when nothing was written yet.
func (w *StatusWriter) Status() int { return w.status }

const maxLoggedText = 256

func loggable(s string) string {
	return strings.ToValidUTF8(s[:min(len(s), maxLoggedText)], "")
}

// loggedPath leaves out which safe and which block a request was for.
func loggedPath(r *http.Request) string {
	if rest, ok := strings.CutPrefix(r.URL.Path, InternalPrefix+safesPath); ok && rest != "" {
		return cmp.Or(Route(r.Context()), InternalPrefix+safesPath+"/{id}")
	}
	// The browser asks for this page address when someone reloads an open vault.
	if strings.HasPrefix(r.URL.Path, "/vault/") {
		return "/vault/{id}"
	}
	return r.URL.Path
}

// observe assigns the request ID, logs the request and turns panics into internal errors.
func observe(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			i := &requestInfo{id: rand.Text()}
			r = r.WithContext(context.WithValue(r.Context(), contextKey{}, i))
			w.Header().Set("X-Request-ID", i.id)
			sw := NewStatusWriter(w)
			defer func() {
				failure := recover()
				if failure != nil && failure != http.ErrAbortHandler {
					log.Error("panic", "request_id", i.id, "panic", failure, "stack", string(debug.Stack()))
					if sw.Status() == 0 {
						WriteError(sw, r, log, NewError(http.StatusInternalServerError, "internal", "internal server error"))
						failure = nil
					}
				}
				status := sw.Status()
				if status == 0 && failure == nil {
					status = http.StatusOK
				}
				log.Info("request", "request_id", i.id, "method", loggable(r.Method), "path", loggable(loggedPath(r)),
					"status", status, "duration_ms", time.Since(start).Milliseconds(), "ip", ClientIP(r))
				if failure != nil {
					// The response is already partly sent, so the connection must be cut.
					panic(http.ErrAbortHandler)
				}
			}()
			next.ServeHTTP(sw, r)
		})
	}
}

// checkHost blocks DNS rebinding; health checks address the server by IP and are exempt.
func checkHost(public *url.URL, log *slog.Logger) Middleware {
	want := hostPort(public.Host, public.Scheme)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != healthPath && hostPort(r.Host, public.Scheme) != want {
				WriteError(w, r, log, BadRequest("unknown host; the server only answers to its public_url"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func hostPort(host, scheme string) string {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = strings.Trim(host, "[]"), ""
	}
	if port == "" {
		port = "443"
		if scheme == "http" {
			port = "80"
		}
	}
	return net.JoinHostPort(strings.ToLower(h), port)
}

// AllowSlowTransfer replaces the server's default deadlines for chunk uploads and downloads.
func AllowSlowTransfer(limit time.Duration) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			setDeadlines(w, limit, limit)
			next.ServeHTTP(w, r)
		})
	}
}

func setDeadlines(w http.ResponseWriter, read, write time.Duration) {
	rc, now := http.NewResponseController(w), time.Now()
	// Only test recorders lack deadlines, and they need none.
	rc.SetReadDeadline(now.Add(read))
	rc.SetWriteDeadline(now.Add(write))
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
