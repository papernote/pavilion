package api

import (
	"errors"
	"net/http"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/devices"
	"pavilion/server/internal/users"
)

// authError translates the failures of the auth, devices and users packages.
func authError(err error) error {
	if limit, ok := errors.AsType[*auth.LimitError](err); ok {
		return RateLimited(limit.RetryAfter)
	}
	is := func(targets ...error) bool {
		for _, t := range targets {
			if errors.Is(err, t) {
				return true
			}
		}
		return false
	}
	switch {
	case is(auth.ErrBusy):
		return RateLimited(time.Second)
	case is(auth.ErrUnauthorized, admin.ErrInvalidToken):
		return Unauthorized(err.Error())
	case is(auth.ErrTOTPRequired):
		return NewError(http.StatusForbidden, "totp_required", err.Error())
	case is(auth.ErrTOTPInvalid):
		return NewError(http.StatusForbidden, "totp_invalid", err.Error())
	case is(auth.ErrWrongPassword, auth.ErrRegistrationClosed, auth.ErrNoPasskeys):
		return Forbidden(err.Error())
	case is(auth.ErrInvalidUsername, auth.ErrPasskey):
		return BadRequest(err.Error())
	case is(auth.ErrNotFound, devices.ErrNotFound):
		return NotFound(err.Error())
	case is(auth.ErrChanged, auth.ErrPasskeyExists, auth.ErrTooManyPasskeys, auth.ErrTOTPEnabled, auth.ErrTOTPDisabled,
		users.ErrUsernameTaken, users.ErrIDTaken, users.ErrVersion, devices.ErrExists, devices.ErrNodesChanged, admin.ErrTokenBound):
		return Conflict(err.Error())
	}
	return err
}

func accountErrors(fn HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := fn(w, r); err != nil {
			return authError(err)
		}
		return nil
	}
}
