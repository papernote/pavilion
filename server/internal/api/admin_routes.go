package api

import (
	"net/http"
	"runtime"
	"strconv"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
)

const (
	adminEventsPage = 100
	backupTimeout   = 30 * time.Minute
)

func registerAdministration(g *Group, d *Deps, tokens *admin.Tokens, service *auth.Service) {
	registerAdminStatus(g, d)
	registerAdminUsers(g, d)
	registerAccountDeletion(g, d, service)
	registerAdminInvites(g, d)
	registerAdminBackups(g, d)

	g.Handle("GET", "/admin/settings", func(w http.ResponseWriter, r *http.Request) error {
		s, err := d.Settings.Get(r.Context())
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, s)
	})
	g.Handle("PATCH", "/admin/settings", func(w http.ResponseWriter, r *http.Request) error {
		var in admin.SettingsPatch
		if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
			return err
		}
		s, err := d.Settings.Patch(r.Context(), in, caller(r), ClientIP(r))
		if err != nil {
			return adminError(err)
		}
		return WriteJSON(w, http.StatusOK, s)
	})
	g.Handle("GET", "/admin/tokens", func(w http.ResponseWriter, r *http.Request) error {
		list, err := tokens.List(r.Context(), "")
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, map[string][]admin.Token{"tokens": list})
	})
	g.Handle("DELETE", "/admin/tokens/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if err := tokens.Delete(r.Context(), caller(r), r.PathValue("id"), "", ClientIP(r)); err != nil {
			return adminError(err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	g.Handle("GET", "/admin/api-usage", func(w http.ResponseWriter, r *http.Request) error {
		s, err := d.Usage.Summary(r.Context())
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, s)
	})
	g.Handle("GET", "/admin/events", func(w http.ResponseWriter, r *http.Request) error {
		var before int64
		if raw := r.URL.Query().Get("before"); raw != "" {
			var err error
			if before, err = strconv.ParseInt(raw, 10, 64); err != nil || before < 1 {
				return BadRequest("before must be an event ID")
			}
		}
		list, err := admin.Events(r.Context(), d.DB, "", before, adminEventsPage)
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, map[string][]admin.EventEntry{"events": list})
	})
}

func registerAdminStatus(g *Group, d *Deps) {
	g.Handle("GET", "/admin/status", func(w http.ResponseWriter, r *http.Request) error {
		counts, err := admin.Count(r.Context(), d.DB)
		if err != nil {
			return err
		}
		free, total, err := admin.DiskSpace(d.Config.StoragePath)
		if err != nil {
			d.Log.Warn("disk space unknown", "error", err)
		}
		var notAfter *int64
		if d.TLSNotAfter != nil {
			at := d.TLSNotAfter().UnixMilli()
			notAfter = &at
		}
		return WriteJSON(w, http.StatusOK, struct {
			Version     string `json:"version"`
			GoVersion   string `json:"go_version"`
			Uptime      int64  `json:"uptime_seconds"`
			Schema      int    `json:"schema_version"`
			Users       int64  `json:"users"`
			Nodes       int64  `json:"nodes"`
			StoredBytes int64  `json:"stored_bytes"`
			Deletions   int64  `json:"scheduled_deletions"`
			DiskFree    int64  `json:"disk_free_bytes"`
			DiskTotal   int64  `json:"disk_total_bytes"`
			TLSNotAfter *int64 `json:"tls_not_after"`
		}{d.Version, runtime.Version(), int64(time.Since(d.Started).Seconds()), d.DB.SchemaVersion(),
			counts.Users, counts.Nodes, counts.StoredBytes, counts.Deletions, free, total, notAfter})
	})
}

func registerAdminUsers(g *Group, d *Deps) {
	g.Handle("GET", "/admin/users", func(w http.ResponseWriter, r *http.Request) error {
		list, err := admin.Accounts(r.Context(), d.DB, "")
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, map[string][]admin.Account{"users": list})
	})
	g.Handle("GET", "/admin/users/{id}/api-usage", func(w http.ResponseWriter, r *http.Request) error {
		days, err := d.Usage.Days(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, map[string][]admin.UsageDay{"days": days})
	})
	g.Handle("PATCH", "/admin/users/{id}", func(w http.ResponseWriter, r *http.Request) error {
		var in admin.UserPatch
		if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
			return err
		}
		id := r.PathValue("id")
		if err := admin.UpdateUser(r.Context(), d.DB, id, in, caller(r), ClientIP(r)); err != nil {
			return adminError(err)
		}
		list, err := admin.Accounts(r.Context(), d.DB, id)
		if err != nil {
			return err
		}
		if len(list) != 1 {
			return NotFound("not found")
		}
		return WriteJSON(w, http.StatusOK, list[0])
	})
}

func registerAdminInvites(g *Group, d *Deps) {
	invites := admin.NewInvites(d.DB)
	g.Handle("GET", "/admin/invites", func(w http.ResponseWriter, r *http.Request) error {
		list, err := invites.List(r.Context())
		if err != nil {
			return err
		}
		return WriteJSON(w, http.StatusOK, map[string][]admin.Invite{"invites": list})
	})
	g.With(LimitCreation()).Handle("POST", "/admin/invites", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			ExpiresAt *int64 `json:"expires_at"`
		}
		if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
			return err
		}
		inv, code, err := invites.Create(r.Context(), caller(r), in.ExpiresAt, ClientIP(r))
		if err != nil {
			return adminError(err)
		}
		return WriteJSON(w, http.StatusOK, struct {
			ID        string `json:"id"`
			Code      string `json:"code"`
			ExpiresAt *int64 `json:"expires_at"`
		}{inv.ID, code, inv.ExpiresAt})
	})
	g.Handle("DELETE", "/admin/invites/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if err := invites.Delete(r.Context(), r.PathValue("id"), caller(r), ClientIP(r)); err != nil {
			return adminError(err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

func registerAdminBackups(g *Group, d *Deps) {
	list := func(w http.ResponseWriter, r *http.Request) error {
		type entry struct {
			Name      string `json:"name"`
			Size      int64  `json:"size"`
			CreatedAt int64  `json:"created_at"`
		}
		backups, err := d.Backups.List()
		if err != nil {
			return err
		}
		out := make([]entry, len(backups))
		for i, b := range backups {
			out[i] = entry{b.Name, b.Size, b.CreatedAt.UnixMilli()}
		}
		return WriteJSON(w, http.StatusOK, map[string][]entry{"backups": out})
	}
	g.Handle("GET", "/admin/backups", list)
	g.With(AllowSlowTransfer(backupTimeout)).Handle("POST", "/admin/backups", func(w http.ResponseWriter, r *http.Request) error {
		if err := d.Backups.Create(r.Context(), caller(r), ClientIP(r)); err != nil {
			return err
		}
		return list(w, r)
	})
}
