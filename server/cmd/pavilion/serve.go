package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/api"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/certs"
	"pavilion/server/internal/config"
	"pavilion/server/internal/database"
	"pavilion/server/internal/instance"
	"pavilion/server/internal/logging"
	"pavilion/server/internal/storage"
	"pavilion/server/internal/web"
)

const (
	certCheckEvery  = 30 * time.Second
	shutdownTimeout = 30 * time.Second
	// Chunk routes extend this with api.AllowSlowTransfer.
	transferTimeout = 2 * time.Minute
	// Go's default of 1 MiB per connection slows parallel chunk uploads on distant connections.
	streamWindow     = 4 << 20
	connectionWindow = 8 << 20
	maxStreams       = 100
)

type app struct {
	cfg   *config.Config
	log   *slog.Logger
	db    *database.DB
	store *storage.Store
	certs *certs.Reloader // nil with insecure_http

	settings *admin.SettingsStore
	usage    *admin.Usage
	backups  *admin.Backups
}

func (c command) serve(ctx context.Context, args []string) error {
	fs, file := c.flags("serve", "")
	cfg, err := c.load(fs, file, args, 0)
	if err != nil {
		return err
	}
	if err := cfg.RequireTLS(); err != nil {
		return err
	}
	log, logFile, err := logging.New(cfg.LogPath, c.stderr)
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer logFile.Close()
	for _, w := range cfg.Warnings {
		log.Warn(w)
	}
	if err := runServer(ctx, cfg, log, c.stderr); err != nil {
		log.Error("server stopped", "error", err)
		return err
	}
	return nil
}

func runServer(ctx context.Context, cfg *config.Config, log *slog.Logger, stderr io.Writer) error {
	a := &app{cfg: cfg, log: log}
	var err error
	if !cfg.InsecureHTTP {
		if a.certs, err = certs.NewReloader(cfg.TLSCert, cfg.TLSKey, log); err != nil {
			return fmt.Errorf("load certificate: %w", err)
		}
	}
	release, err := instance.Lock(cfg)
	if err != nil {
		return err
	}
	defer release()
	if a.store, err = storage.New(cfg.StoragePath, cfg.UploadsPath); err != nil {
		return fmt.Errorf("open storage: %w", err)
	}
	// Before the database is opened, because that would create or migrate the wrong one.
	if err := instance.Verify(ctx, cfg.DatabasePath, a.store); err != nil {
		return err
	}
	if a.db, err = database.Open(ctx, cfg.DatabasePath, cfg.BackupPath); err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer a.db.Close()
	if err := instance.Adopt(ctx, a.db, a.store); err != nil {
		return fmt.Errorf("pair database and storage: %w", err)
	}
	if err := a.store.CleanTemp(); err != nil {
		log.Warn("temporary files could not be removed", "error", err)
	}
	a.settings = admin.NewSettingsStore(a.db)
	a.usage = admin.NewUsage(a.db, log)
	a.backups = admin.NewBackups(a.db, cfg.BackupPath, a.settings)
	setupToken, err := auth.NewSetupToken(ctx, a.db)
	if err != nil {
		return fmt.Errorf("create setup token: %w", err)
	}
	handler, err := a.handler(setupToken)
	if err != nil {
		return err
	}

	type listener struct {
		server *http.Server
		ln     net.Listener
	}
	var listeners []listener
	defer func() {
		for _, l := range listeners {
			l.ln.Close()
		}
	}()
	listen := func(addr string, h http.Handler) error {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		listeners = append(listeners, listener{newHTTPServer(h, log), limitConns(ln, maxConns, maxClientConns)})
		return nil
	}
	if err := listen(cfg.Listen, handler); err != nil {
		return err
	}
	if cfg.HTTPRedirectListen != "" {
		if err := listen(cfg.HTTPRedirectListen, api.RedirectToHTTPS(cfg.Origin())); err != nil {
			return err
		}
	}

	if setupToken != "" {
		// The log file must never contain the token, so it bypasses the logger.
		fmt.Fprintf(stderr, "\nNo account exists yet. Create the administrator at %s with this setup token:\n\n    %s\n\n", cfg.Origin(), setupToken)
	}

	// Deferred so that the jobs end after the server has drained and before the database closes.
	defer startJobs(log, a.jobs())()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := make(chan error, len(listeners))
	for i, l := range listeners {
		secure := i == 0 && a.certs != nil
		if secure {
			l.server.TLSConfig = a.certs.TLSConfig()
			go a.certs.Watch(ctx, certCheckEvery)
		}
		go func() {
			if secure {
				failed <- l.server.ServeTLS(l.ln, "", "")
			} else {
				failed <- l.server.Serve(l.ln)
			}
		}()
		log.Info("listening", "address", l.ln.Addr().String(), "tls", secure)
	}
	log.Info("server started", "version", version, "public_url", cfg.Origin().String(), "schema_version", a.db.SchemaVersion())
	if cfg.InsecureHTTP {
		log.Warn("insecure_http is on: traffic is not encrypted")
	}

	select {
	case err = <-failed:
	case <-ctx.Done():
		log.Info("shutting down")
	}
	stopCtx, stop := context.WithTimeout(context.Background(), shutdownTimeout)
	defer stop()
	for _, l := range listeners {
		if shutdownErr := l.server.Shutdown(stopCtx); shutdownErr != nil {
			log.Warn("closing connections that did not finish in time", "error", shutdownErr)
			err = errors.Join(err, l.server.Close())
		}
	}
	return err
}

func (a *app) handler(setupToken string) (http.Handler, error) {
	frontend, err := web.Handler()
	if err != nil {
		return nil, err
	}
	router := api.NewRouter(api.Options{
		PublicURL: a.cfg.Origin(),
		Proxies:   a.cfg.Proxies(),
		Log:       a.log,
		Web:       frontend,
		Health:    a.db.Ping,
	})
	deps := &api.Deps{
		SetupToken: setupToken,
		Config:     a.cfg,
		Log:        a.log,
		DB:         a.db,
		Store:      a.store,
		Settings:   a.settings,
		Usage:      a.usage,
		Backups:    a.backups,
		Version:    version,
		Started:    time.Now(),
	}
	if a.certs != nil {
		deps.TLSNotAfter = a.certs.NotAfter
	}
	api.Register(router, deps)
	return router.Handler(), nil
}

func newHTTPServer(h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       transferTimeout,
		WriteTimeout:      transferTimeout,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		HTTP2:             &http.HTTP2Config{MaxConcurrentStreams: maxStreams, MaxReceiveBufferPerStream: streamWindow, MaxReceiveBufferPerConnection: connectionWindow},
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}
