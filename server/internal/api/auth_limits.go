package api

import (
	"net/http"

	"pavilion/server/internal/auth"
)

// LimitLookups slows down username probing per signed-in user.
func LimitLookups() Middleware { return limitUser(auth.LookupRule) }

// LimitCreation slows down adding devices, tokens and invites per user.
func LimitCreation() Middleware { return limitUser(auth.CreationRule) }

// LimitSharing slows down adding shares per user.
func LimitSharing() Middleware { return limitUser(auth.SharingRule) }

const (
	// A full download of a large share needs one request per chunk and file.
	publicRate  = 20
	publicBurst = 600
)

// limitPublic slows down visitors of public links per address.
func limitPublic() Middleware {
	return limitRate(publicRate, publicBurst, func(r *http.Request) string { return externalIPKey(ClientIP(r)) })
}

// limitRate has its own token buckets per call.
func limitRate(rate, burst float64, key func(*http.Request) string) Middleware {
	limits := newExternalLimiter(rate, burst)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if wait, ok := limits.allow(key(r)); !ok {
				WriteError(w, r, nil, RateLimited(wait))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// limitUser has its own counters per call and must run after an access check.
func limitUser(rule auth.Rule) Middleware {
	limits := auth.NewLimiter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := limits.Allow(caller(r).UserID, rule); err != nil {
				WriteError(w, r, nil, authError(err))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
