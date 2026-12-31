package api

import (
	"database/sql"
	"net/http"

	"pavilion/server/internal/accounts"
	"pavilion/server/internal/auth"
)

func registerAccountDeletion(g *Group, d *Deps, service *auth.Service) {
	deletions := accounts.NewService(d.DB, d.Store, d.Settings, d.Log)
	const path = "/admin/users/{id}/deletion"
	g.Handle("GET", path, domain(func(w http.ResponseWriter, r *http.Request) error {
		loss, err := deletions.Loss(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, loss)
	}))
	g.Handle("POST", path, accountErrors(domain(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			CurrentAuthKey Bytes  `json:"current_auth_key"`
			Username       string `json:"username"`
		}
		if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
			return err
		}
		if err := checkKey("current_auth_key", in.CurrentAuthKey); err != nil {
			return err
		}
		p := caller(r)
		proof, err := service.ProvePassword(r.Context(), p, in.CurrentAuthKey, ClientIP(r))
		if err != nil {
			return err
		}
		return noContent(w, service.Proven(r.Context(), p, proof, func(tx *sql.Tx) error {
			return deletions.Schedule(r.Context(), tx, actor(r), r.PathValue("id"), in.Username)
		}))
	})))
	g.Handle("DELETE", path, domain(func(w http.ResponseWriter, r *http.Request) error {
		return noContent(w, deletions.Cancel(r.Context(), actor(r), r.PathValue("id")))
	}))
}
