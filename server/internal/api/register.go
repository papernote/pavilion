package api

import (
	"log/slog"
	"sync"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/config"
	"pavilion/server/internal/database"
	"pavilion/server/internal/storage"
)

// Deps is what the handlers need from the running server.
type Deps struct {
	Config      *config.Config
	Log         *slog.Logger
	DB          *database.DB
	Store       *storage.Store
	Settings    *admin.SettingsStore
	Usage       *admin.Usage
	Backups     *admin.Backups
	SetupToken  string // empty once a user exists
	Version     string
	Started     time.Time
	TLSNotAfter func() time.Time // nil without TLS

	spoolOnce   sync.Once
	spool       *spooler
	publicSpool *spooler
}

// Register adds every route; each area owns one file and its own middleware.
func Register(rt *Router, d *Deps) {
	service := auth.New(auth.Options{DB: d.DB, Settings: d.Settings, Log: d.Log, Origin: d.Config.Origin(), SetupToken: d.SetupToken})
	registerAuth(rt, d, service)
	registerFiles(rt, d)
	registerSafes(rt, d, service)
	registerAdmin(rt, d, service)
}
