package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"pavilion/server/internal/database"
)

func TestJobsAreIndependentAndStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs buffer
		counts := map[string]int{}
		count := func(name string) { counts[name]++ }
		stop := startJobs(slog.New(slog.NewTextHandler(&logs, nil)), []job{
			{"fails", time.Minute, func(context.Context) error { return errors.New("broken") }},
			{"panics", time.Minute, func(context.Context) error { panic("boom") }},
			{"works", time.Minute, func(context.Context) error { count("works"); return nil }},
			{"blocks", time.Minute, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		})
		time.Sleep(3*time.Minute + time.Second)
		stop()
		if counts["works"] != 4 {
			t.Errorf("ran %d times", counts["works"])
		}
		for _, want := range []string{"broken", "boom"} {
			if n := strings.Count(logs.String(), want); n < 4 {
				t.Errorf("%q logged %d times", want, n)
			}
		}
		if strings.Contains(logs.String(), "job=blocks") {
			t.Error("cancellation was logged as a failure")
		}
	})
}

func TestServerRunsJobsAndFlushesOnShutdown(t *testing.T) {
	i := newInstance(t)
	if _, err := i.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	stop := i.start(t)
	resp, err := i.client(t).Get("https://" + i.addr + "/api/v1/external/me")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 403 || !strings.Contains(string(body), "external_api_disabled") {
		t.Errorf("fresh server: %d %s", resp.StatusCode, body)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		all, err := database.ListBackups(i.path("backups"))
		if err != nil {
			t.Fatal(err)
		}
		if len(all) == 1 && all[0].Kind == database.KindScheduled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no scheduled backup: %v", all)
		}
	}
	stop()
	db, err := database.Open(t.Context(), i.path("db/pavilion.db"), i.path("backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.Read().QueryRow(`SELECT count(*) FROM api_requests WHERE status = 403`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d requests recorded, %v", n, err)
	}
}
