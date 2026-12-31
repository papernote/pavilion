package main

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"pavilion/server/internal/accounts"
	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/folders"
	"pavilion/server/internal/safes"
	"pavilion/server/internal/uploads"
)

// job is periodic work; a failed run is logged and tried again at the next interval.
type job struct {
	name  string
	every time.Duration
	run   func(context.Context) error
}

// startJobs runs jobs at once and then per interval; stop cancels them and waits.
func startJobs(log *slog.Logger, jobs []job) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() {
			tick := time.NewTicker(j.every)
			defer tick.Stop()
			for {
				if err := j.runOnce(ctx); err != nil && ctx.Err() == nil {
					log.Error("background job failed", "job", j.name, "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		})
	}
	return func() {
		cancel()
		wg.Wait()
	}
}

func (j job) runOnce(ctx context.Context) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return j.run(ctx)
}

func (a *app) jobs() []job {
	up := uploads.NewService(a.db, a.store, a.settings, a.log)
	return []job{
		{"api usage", time.Second, func(ctx context.Context) error { a.usage.Run(ctx); return nil }},
		{"scheduled backup", time.Minute, a.backups.RunDue},
		{"upload expiry", 15 * time.Minute, up.Expire},
		{"upload sweep", 6 * time.Hour, up.Sweep},
		{"released contents", 15 * time.Minute, up.PurgeReleased},
		{"trash cleanup", time.Hour, folders.NewService(a.db, a.store, a.log).ExpireTrash},
		{"account deletion", 15 * time.Minute, accounts.NewService(a.db, a.store, a.settings, a.log).RunDue},
		{"vault cleanup", 15 * time.Minute, safes.NewService(a.db, a.store, a.log).Purge},
		{"credential cleanup", 15 * time.Minute, func(ctx context.Context) error { return admin.CleanCredentials(ctx, a.db) }},
		{"session cleanup", 15 * time.Minute, func(ctx context.Context) error { return auth.Cleanup(ctx, a.db) }},
		{"history cleanup", time.Hour, func(ctx context.Context) error { return admin.TrimHistory(ctx, a.db) }},
	}
}
