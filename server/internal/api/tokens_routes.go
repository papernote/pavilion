package api

import (
	"net/http"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/identity"
)

func registerTokens(g *Group, d *Deps, tokens *admin.Tokens) {
	g.Handle("GET", "/tokens", func(w http.ResponseWriter, r *http.Request) error {
		s, err := d.Settings.Get(r.Context())
		if err != nil {
			return err
		}
		list, err := tokens.List(r.Context(), caller(r).UserID)
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, struct {
			Enabled bool          `json:"external_api_enabled"`
			Tokens  []admin.Token `json:"tokens"`
		}{s.ExternalAPIEnabled, list})
	})
	g.With(LimitCreation()).Handle("POST", "/tokens", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name      string           `json:"name"`
			Scopes    []identity.Scope `json:"scopes"`
			ExpiresAt *int64           `json:"expires_at"`
		}
		if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
			return err
		}
		token, secret, err := tokens.Create(r.Context(), caller(r), in.Name, in.Scopes, in.ExpiresAt, ClientIP(r))
		if err != nil {
			return adminError(err)
		}
		return WriteJSON(w, http.StatusOK, struct {
			Token  admin.Token `json:"token"`
			Secret string      `json:"secret"`
		}{token, secret})
	})
	g.Handle("DELETE", "/tokens/{id}", func(w http.ResponseWriter, r *http.Request) error {
		p := caller(r)
		if err := tokens.Delete(r.Context(), p, r.PathValue("id"), p.UserID, ClientIP(r)); err != nil {
			return adminError(err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}
