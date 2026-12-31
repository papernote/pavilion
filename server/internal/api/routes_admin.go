package api

import (
	"errors"
	"net/http"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/identity"
)

func registerAdmin(rt *Router, d *Deps, service *auth.Service) {
	if d.Usage == nil {
		d.Usage = admin.NewUsage(d.DB, d.Log)
	}
	if d.Backups == nil {
		d.Backups = admin.NewBackups(d.DB, d.Config.BackupPath, d.Settings)
	}
	tokens := admin.NewTokens(d.DB)
	registerTokens(rt.Internal.With(RequireDevice), d, tokens)
	registerAdministration(rt.Internal.With(RequireAdmin), d, tokens, service)
	rt.External.Use(newExternalGate(rt, d, tokens).middleware)
	registerExternal(rt.External, d, tokens, service)
}

func adminError(err error) error {
	if input, ok := errors.AsType[admin.InputError](err); ok {
		return BadRequest(string(input))
	}
	switch {
	case errors.Is(err, admin.ErrNotFound):
		return NotFound("not found")
	case errors.Is(err, admin.ErrLastAdmin), errors.Is(err, admin.ErrDeletionScheduled):
		return Conflict(err.Error())
	}
	return err
}

// caller is only used behind middleware that already requires a principal.
func caller(r *http.Request) identity.Principal {
	p, _ := identity.From(r.Context())
	return p
}
