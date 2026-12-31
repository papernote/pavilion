package api

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"time"

	"pavilion/server/internal/auth"
	"pavilion/server/internal/identity"
)

const (
	sessionCookie      = "__Host-pavilion_session"
	deviceCookiePrefix = "__Host-pavilion_device_"
	deviceCookieAge    = 400 * 24 * time.Hour
)

func (a *authHandlers) client(r *http.Request) auth.Client {
	p, _ := identity.From(r.Context())
	return auth.Client{
		IP:        ClientIP(r),
		UserAgent: r.UserAgent(),
		SessionID: p.SessionID,
		DeviceCookie: func(userID string) string {
			return cookieValue(r, deviceCookiePrefix+userID)
		},
	}
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

// authenticate protects every internal route, including those that no handler matches.
func (a *authHandlers) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		changes := changesState(r)
		if changes && !sameOrigin(r.Header.Get("Origin"), a.origin) {
			WriteError(w, r, a.log, NewError(http.StatusForbidden, "csrf", "the request does not come from this site"))
			return
		}
		c, ok, err := a.auth.Authenticate(r.Context(), cookieValue(r, sessionCookie), a.client(r))
		if err != nil {
			WriteError(w, r, a.log, err)
			return
		}
		if ok {
			if changes && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(c.CSRFToken)) != 1 {
				WriteError(w, r, a.log, NewError(http.StatusForbidden, "csrf", "the X-CSRF-Token header is missing or wrong"))
				return
			}
			release, held, err := holdBody(r, a.bodies, c.UserID)
			defer release()
			if err == nil && held {
				c, ok, err = a.auth.Authenticate(r.Context(), cookieValue(r, sessionCookie), a.client(r))
			}
			if err != nil {
				WriteError(w, r, a.log, err)
				return
			}
		}
		if ok {
			r = r.WithContext(identity.With(r.Context(), c.Principal))
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(header string, public *url.URL) bool {
	u, err := url.Parse(header)
	return err == nil && u.Host != "" && u.Scheme == public.Scheme && hostPort(u.Host, u.Scheme) == hostPort(public.Host, public.Scheme)
}

func setCookie(w http.ResponseWriter, name, value string, age time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(age.Seconds())}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func setDeviceCookie(w http.ResponseWriter, userID, value string) {
	setCookie(w, deviceCookiePrefix+userID, value, deviceCookieAge)
}
