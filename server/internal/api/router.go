// Package api routes HTTP requests and holds the internal and external handlers.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"pavilion/server/internal/web"
)

const (
	InternalPrefix = "/api/v1"
	ExternalPrefix = "/api/v1/external"
	healthPath     = "/healthz"
)

// HandlerFunc handles a request; a returned error is written by WriteError.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

type Options struct {
	PublicURL *url.URL
	// Proxies may name the client in X-Forwarded-For; the zero value trusts nobody.
	Proxies netip.Prefix
	Log     *slog.Logger
	Web     http.Handler
	Health  func(context.Context) error
}

// Router keeps the internal and external APIs in separate groups with separate middleware.
type Router struct {
	Internal *Group
	External *Group
	opts     Options
}

func NewRouter(o Options) *Router {
	return &Router{
		Internal: newGroup(InternalPrefix, o.Log),
		External: newGroup(ExternalPrefix, o.Log),
		opts:     o,
	}
}

// Handler builds the complete handler; register all routes and middleware before calling it.
func (rt *Router) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(ExternalPrefix+"/", rt.External.build())
	mux.Handle(InternalPrefix+"/", rt.Internal.build())
	mux.Handle("/api/", rt.handle(func(http.ResponseWriter, *http.Request) error {
		return NotFound("no such endpoint")
	}))
	mux.Handle("GET "+healthPath, rt.handle(rt.health))
	mux.Handle("/", rt.opts.Web)
	return chain(mux, trustProxies(rt.opts.Proxies), observe(rt.opts.Log), limitRequests(maxRequests, maxClientRequests), discardUnread, web.SecurityHeaders, checkHost(rt.opts.PublicURL, rt.opts.Log))
}

func (rt *Router) handle(fn HandlerFunc) http.Handler {
	return noStore(adapt(fn, rt.opts.Log))
}

func (rt *Router) health(w http.ResponseWriter, r *http.Request) error {
	if err := rt.opts.Health(r.Context()); err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type Group struct {
	prefix string
	log    *slog.Logger
	mux    *http.ServeMux
	shared *[]Middleware
	route  []Middleware
}

func newGroup(prefix string, log *slog.Logger) *Group {
	return &Group{prefix: prefix, log: log, mux: http.NewServeMux(), shared: new([]Middleware)}
}

// Use adds middleware that runs on every request below the prefix, even when no route matches.
func (g *Group) Use(mw ...Middleware) {
	*g.shared = append(*g.shared, mw...)
}

// With returns a view of the group whose routes also run mw, after the shared middleware.
func (g *Group) With(mw ...Middleware) *Group {
	c := *g
	c.route = slices.Concat(g.route, mw)
	return &c
}

// Handle registers a handler for a method and a path relative to the prefix, such as "/nodes/{id}".
func (g *Group) Handle(method, path string, fn HandlerFunc) {
	pattern := g.prefix + path
	h := chain(adapt(fn, g.log), g.route...)
	g.mux.Handle(method+" "+pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info(r.Context()).route = pattern
		h.ServeHTTP(w, r)
	}))
}

func (g *Group) build() http.Handler {
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ServeMux would answer unmatched requests in plain text.
		if _, pattern := g.mux.Handler(r); pattern == "" {
			WriteError(w, r, g.log, NotFound("no such endpoint"))
			return
		}
		g.mux.ServeHTTP(w, r)
	})
	return noStore(chain(dispatch, *g.shared...))
}

func adapt(fn HandlerFunc, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			WriteError(w, r, log, err)
		}
	})
}

// chain wraps h so that the first middleware runs first.
func chain(h http.Handler, mw ...Middleware) http.Handler {
	for _, m := range slices.Backward(mw) {
		h = m(h)
	}
	return h
}

// RedirectToHTTPS sends every request to the same path on the public URL.
func RedirectToHTTPS(public *url.URL) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/") {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		target := url.URL{Scheme: public.Scheme, Host: public.Host, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}
		http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
	})
}
