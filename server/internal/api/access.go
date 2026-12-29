package api

import (
	"net/http"

	"pavilion/server/internal/identity"
)

// RequireSession is access level S of the API contract.
func RequireSession(next http.Handler) http.Handler {
	return require(next, func(identity.Principal) error { return nil })
}

// RequireDevice is level D, and also guards external routes that need a device.
func RequireDevice(next http.Handler) http.Handler {
	return require(next, hasDevice)
}

// RequireAdmin is level A.
func RequireAdmin(next http.Handler) http.Handler {
	return require(next, func(p identity.Principal) error {
		if !p.Admin || p.SessionID == "" {
			return Forbidden("administrator access required")
		}
		return hasDevice(p)
	})
}

// RequireScope limits external routes; sessions always pass.
func RequireScope(s identity.Scope) Middleware {
	return func(next http.Handler) http.Handler {
		return require(next, func(p identity.Principal) error { return CheckScope(p, s) })
	}
}

// CheckScope is for routes whose scope depends on the object, such as file or folder.
func CheckScope(p identity.Principal, s identity.Scope) error {
	if !p.Can(s) {
		return NewError(http.StatusForbidden, "insufficient_scope", "the token lacks the scope "+string(s))
	}
	return nil
}

func hasDevice(p identity.Principal) error {
	if p.DeviceID == "" {
		return NewError(http.StatusForbidden, "device_required", "register this device first")
	}
	return nil
}

func require(next http.Handler, check func(identity.Principal) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := identity.From(r.Context())
		if !ok {
			WriteError(w, r, nil, Unauthorized("sign in first"))
			return
		}
		if err := check(p); err != nil {
			WriteError(w, r, nil, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}
