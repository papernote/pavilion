package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
)

const (
	externalIPRate     = 400
	externalIPBurst    = 4000
	externalTokenRate  = 200
	externalTokenBurst = 2000

	routeUnmatched = "unmatched"
)

type externalGate struct {
	log      *slog.Logger
	settings *admin.SettingsStore
	tokens   *admin.Tokens
	usage    *admin.Usage
	mux      *http.ServeMux
	byIP     *externalLimiter
	byToken  *externalLimiter
	bodies   *files.Slots
}

func newExternalGate(rt *Router, d *Deps, tokens *admin.Tokens) *externalGate {
	return &externalGate{
		log:      d.Log,
		settings: d.Settings,
		tokens:   tokens,
		usage:    d.Usage,
		mux:      rt.External.mux,
		byIP:     newExternalLimiter(externalIPRate, externalIPBurst),
		byToken:  newExternalLimiter(externalTokenRate, externalTokenBurst),
		bodies:   files.NewSlots(userBodies),
	}
}

func (g *externalGate) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := NewStatusWriter(w)
		var p identity.Principal
		finished := false
		defer func() {
			status := sw.Status()
			if status == 0 {
				status = http.StatusOK
				if !finished {
					status = http.StatusInternalServerError
				}
			}
			g.usage.Record(admin.APIRequest{
				At: time.Now().UnixMilli(), TokenID: p.TokenID, UserID: p.UserID, DeviceID: p.DeviceID,
				Method: knownMethod(r.Method), Route: g.route(r), Status: status, IP: ClientIP(r),
			})
		}()
		var err error
		release := func() {}
		defer func() { release() }()
		if p, release, err = g.admit(r); err != nil {
			WriteError(sw, r, g.log, err)
		} else {
			next.ServeHTTP(sw, r.WithContext(identity.With(r.Context(), p)))
		}
		finished = true
	})
}

// admit must check the switch before anything that depends on the credentials.
func (g *externalGate) admit(r *http.Request) (p identity.Principal, release func(), err error) {
	release = func() {}
	if err := g.checkEnabled(r); err != nil {
		return p, release, err
	}
	if wait, ok := g.byIP.allow(externalIPKey(ClientIP(r))); !ok {
		return p, release, RateLimited(wait)
	}
	if p, err = g.authenticate(r); err != nil {
		return identity.Principal{}, release, err
	}
	if wait, ok := g.byToken.allow(p.TokenID); !ok {
		return p, release, RateLimited(wait)
	}
	release, held, err := holdBody(r, g.bodies, p.UserID)
	if err != nil || !held {
		return p, release, err
	}
	if err := g.checkEnabled(r); err != nil {
		return p, release, err
	}
	p, err = g.authenticate(r)
	return p, release, err
}

func (g *externalGate) checkEnabled(r *http.Request) error {
	s, err := g.settings.Get(r.Context())
	if err == nil && !s.ExternalAPIEnabled {
		err = NewError(http.StatusForbidden, "external_api_disabled", "the external API is disabled on this server")
	}
	return err
}

func (g *externalGate) authenticate(r *http.Request) (identity.Principal, error) {
	p, err := g.tokens.Authenticate(r.Context(), bearerToken(r))
	if errors.Is(err, admin.ErrInvalidToken) {
		err = Unauthorized("the API token is missing or not valid")
	}
	return p, err
}

func bearerToken(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	scheme, token, _ := strings.Cut(values[0], " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return token
}

// route finds the pattern even for requests that were rejected before routing.
func (g *externalGate) route(r *http.Request) string {
	_, pattern := g.mux.Handler(r)
	_, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return routeUnmatched
	}
	return path
}

func knownMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return m
	}
	return "OTHER"
}
