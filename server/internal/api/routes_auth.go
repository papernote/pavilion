package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"

	"pavilion/server/internal/auth"
	"pavilion/server/internal/database"
	"pavilion/server/internal/files"
)

type authHandlers struct {
	auth    *auth.Service
	db      *database.DB
	log     *slog.Logger
	origin  *url.URL
	version string

	sendSpooled func(http.ResponseWriter, *http.Request, func(context.Context, io.Writer) error) error

	bodies         *files.Slots
	rotations      *files.Slots
	rotationRate   *auth.Limiter
	rotationMemory memoryBudget
}

func registerAuth(rt *Router, d *Deps, service *auth.Service) {
	a := &authHandlers{
		auth: service, db: d.DB, log: d.Log, origin: d.Config.Origin(), version: d.Version, sendSpooled: d.sendSpooled,
		bodies: files.NewSlots(userBodies), rotations: files.NewSlots(1), rotationRate: auth.NewLimiter(),
	}
	rt.Internal.Use(a.authenticate)
	public, session, device := rt.Internal, rt.Internal.With(RequireSession), rt.Internal.With(RequireDevice)
	for _, route := range []struct {
		group        *Group
		method, path string
		handler      HandlerFunc
	}{
		{public, "GET", "/status", a.status},
		{public, "POST", "/auth/prelogin", a.prelogin},
		{public, "POST", "/auth/register", a.register},
		{public, "POST", "/auth/login", a.login},
		{session, "POST", "/auth/logout", a.logout},
		{public, "POST", "/auth/passkey/begin", a.passkeyLoginBegin},
		{public, "POST", "/auth/passkey/finish", a.passkeyLoginFinish},
		{public, "POST", "/auth/recovery/start", a.recoveryStart},
		{public, "POST", "/auth/recovery/finish", a.recoveryFinish},

		{session, "GET", "/session", a.session},
		{device, "POST", "/account/password", a.changePassword},
		{device, "POST", "/account/recovery", a.changeRecovery},
		{session, "GET", "/account/sessions", a.sessions},
		{session, "DELETE", "/account/sessions/{id}", a.revokeSession},
		{session, "GET", "/account/events", a.events},
		{session, "GET", "/account/passkeys", a.passkeys},
		{device, "POST", "/account/passkeys/begin", a.passkeyBegin},
		{device, "POST", "/account/passkeys/finish", a.passkeyFinish},
		{device, "DELETE", "/account/passkeys/{id}", a.removePasskey},
		{session, "GET", "/account/totp", a.totp},
		{device, "POST", "/account/totp/enable", a.enableTOTP},
		{device, "POST", "/account/totp/disable", a.disableTOTP},

		{session, "GET", "/devices", a.devices},
		{session.With(LimitCreation()), "POST", "/devices", a.addDevice},
		{device, "DELETE", "/devices/{id}", a.removeDevice},
		{session, "POST", "/vault/unlock", a.unlockVault},
		{device, "GET", "/vault/keys", a.vaultKeys},
		{device, "POST", "/vault/rotate", a.rotateVault},
	} {
		route.group.Handle(route.method, route.path, accountErrors(route.handler))
	}
}

func (a *authHandlers) status(w http.ResponseWriter, r *http.Request) error {
	initialized, open, err := a.auth.Status(r.Context())
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Initialized      bool   `json:"initialized"`
		RegistrationOpen bool   `json:"registration_open"`
		Version          string `json:"version"`
	}{initialized, open, a.version})
}

func (a *authHandlers) session(w http.ResponseWriter, r *http.Request) error {
	p := caller(r)
	return a.writeSession(w, r, p.UserID, p.SessionID, p.DeviceID, false)
}

func (a *authHandlers) writeSession(w http.ResponseWriter, r *http.Request, userID, sessionID, deviceID string, passwordProven bool) error {
	st, err := a.auth.State(r.Context(), userID, sessionID, deviceID, passwordProven)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newSessionView(st))
}

// grant sets the cookies of a new session and answers with it.
func (a *authHandlers) grant(w http.ResponseWriter, r *http.Request, g auth.Grant) error {
	setCookie(w, sessionCookie, g.SessionToken, auth.SessionLifetime)
	if g.DeviceCookie != "" {
		setDeviceCookie(w, g.UserID, g.DeviceCookie)
	}
	return a.writeSession(w, r, g.UserID, g.SessionID, g.DeviceID, g.PasswordProven)
}
