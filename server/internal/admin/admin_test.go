package admin

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
)

func open(t *testing.T) (*database.DB, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := database.Open(context.Background(), filepath.Join(dir, "p.db"), filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	return db, filepath.Join(dir, "backups")
}

func openForTest(t *testing.T) *database.DB {
	db, _ := open(t)
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t *testing.T, db *database.DB, query string, args ...any) {
	t.Helper()
	if err := db.Write(context.Background(), func(tx *sql.Tx) error { _, err := tx.Exec(query, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func scalar[T any](t *testing.T, db *database.DB, query string, args ...any) (out T) {
	t.Helper()
	if err := db.Read().QueryRow(query, args...).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// addUser also signs the user in.
func addUser(t *testing.T, db *database.DB, id, role string) identity.Principal {
	t.Helper()
	exec(t, db, `INSERT INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope, vault_recovery_envelope,
		account_public_key, account_private_envelope, created_at) VALUES (?1, ?1, ?2, '{}', '', x'', x'', x'', x'', x'', 0)`, id, role)
	exec(t, db, `INSERT INTO sessions (id, token_hash, csrf_token, user_id, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES (?1, CAST(?1 AS BLOB), '', ?1, 0, 0, ?2, '', '')`, id, int64(maxSafeInteger))
	return identity.Principal{UserID: id, Username: id, Admin: role == "admin", SessionID: id}
}

func addDevice(t *testing.T, db *database.DB, id, user string) {
	t.Helper()
	exec(t, db, `INSERT INTO devices (id, user_id, name, kind, public_key, envelope, created_at, last_seen_at)
		VALUES (?, ?, 'd', 'cli', x'', x'01', 0, 0)`, id, user)
}

func TestLastAdminUnderConcurrency(t *testing.T) {
	db := openForTest(t)
	a, b := addUser(t, db, "a", "admin"), addUser(t, db, "b", "admin")
	yes, user := true, "user"
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Go(func() { errs[0] = UpdateUser(t.Context(), db, "a", UserPatch{Disabled: &yes}, a, "") })
	wg.Go(func() { errs[1] = UpdateUser(t.Context(), db, "b", UserPatch{Role: &user}, b, "") })
	wg.Wait()
	if errors.Is(errs[0], ErrLastAdmin) == errors.Is(errs[1], ErrLastAdmin) {
		t.Fatalf("want exactly one refusal: %v", errs)
	}
	if n := scalar[int](t, db, `SELECT count(*) FROM users WHERE role = 'admin' AND disabled = 0`); n != 1 {
		t.Fatalf("%d admins left", n)
	}
	last := a
	if errs[0] == nil {
		last = b
	}
	if err := UpdateUser(t.Context(), db, "zz", UserPatch{}, last, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user: %v", err)
	}
}

func TestEnablingAgainRestartsTheTrash(t *testing.T) {
	db := openForTest(t)
	admin := addUser(t, db, "a", "admin")
	addUser(t, db, "u", "user")
	exec(t, db, `INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at, trashed_at)
		VALUES ('live', 'u', 'folder', x'', x'', 0, 0, NULL), ('trashed', 'u', 'folder', x'', x'', 0, 0, 5), ('other', 'a', 'folder', x'', x'', 0, 0, 5)`)
	trashed := func(id string) int64 {
		return scalar[int64](t, db, `SELECT coalesce(trashed_at, 0) FROM nodes WHERE id = ?`, id)
	}
	for _, step := range []struct {
		disabled, restarts bool
	}{{false, false}, {true, false}, {false, true}} {
		if err := UpdateUser(t.Context(), db, "u", UserPatch{Disabled: &step.disabled}, admin, ""); err != nil {
			t.Fatal(err)
		}
		if restarted := trashed("trashed") > 5; restarted != step.restarts || trashed("live") != 0 || trashed("other") != 5 {
			t.Fatalf("%+v: trashed at %d, %d and %d", step, trashed("trashed"), trashed("live"), trashed("other"))
		}
	}
}

func TestTokenLifecycle(t *testing.T) {
	db := openForTest(t)
	owner := addUser(t, db, "u", "admin")
	tokens := NewTokens(db)
	ctx := t.Context()
	tok, secret, err := tokens.Create(ctx, owner, "cli", []identity.Scope{identity.SharesRead, identity.FilesRead, identity.FilesRead}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(tok.Scopes) != "[files:read shares:read]" {
		t.Errorf("scopes = %v", tok.Scopes)
	}
	p, err := tokens.Authenticate(ctx, secret)
	if err != nil || p.Admin || p.SessionID != "" || p.TokenID != tok.ID || p.UserID != "u" {
		t.Fatalf("%+v %v", p, err)
	}

	// The secret itself may contain underscores.
	id, part, ok := parseToken("pvl_ab_c_d_e")
	if !ok || id != "ab" || part != "c_d_e" {
		t.Errorf("parsed %q %q %v", id, part, ok)
	}
	for _, bad := range []string{"", "pvl", "pvl_" + tok.ID, "pvl_" + tok.ID + "_", secret + "x", "abc" + secret[3:], "pvl_" + strings.Repeat("0", 32) + secret[36:], secret[:len(secret)-1]} {
		if _, err := tokens.Authenticate(ctx, bad); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%q: %v", bad, err)
		}
	}

	exec(t, db, `UPDATE users SET disabled = 1`)
	if _, err := tokens.Authenticate(ctx, secret); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("disabled owner: %v", err)
	}
	exec(t, db, `UPDATE users SET disabled = 0`)
	exec(t, db, `UPDATE api_tokens SET expires_at = ?`, time.Now().UnixMilli())
	if _, err := tokens.Authenticate(ctx, secret); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("expired: %v", err)
	}

	past := time.Now().UnixMilli() - 1
	if _, _, err := tokens.Create(ctx, owner, "x", nil, &past, ""); err == nil {
		t.Error("accepted a past expiry")
	}
	if _, _, err := tokens.Create(ctx, owner, "x", []identity.Scope{"admin"}, nil, ""); err == nil {
		t.Error("accepted an unknown scope")
	}
	if _, _, err := tokens.Create(ctx, owner, " \n", nil, nil, ""); err == nil {
		t.Error("accepted an empty name")
	}
}

func TestDeletingTokenDeletesDevice(t *testing.T) {
	db := openForTest(t)
	owner := addUser(t, db, "u", "user")
	tokens := NewTokens(db)
	tok, _, err := tokens.Create(t.Context(), owner, "cli", nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	addDevice(t, db, "d", "u")
	bind := func(device string) error {
		return db.Write(t.Context(), func(tx *sql.Tx) error { return tokens.BindTx(t.Context(), tx, tok.ID, device) })
	}
	if err := bind("d"); err != nil {
		t.Fatal(err)
	}
	if err := bind("d"); !errors.Is(err, ErrTokenBound) {
		t.Fatalf("second bind: %v", err)
	}
	if err := tokens.Delete(t.Context(), owner, tok.ID, "other", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign delete: %v", err)
	}
	if err := tokens.Delete(t.Context(), owner, tok.ID, "u", ""); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int](t, db, `SELECT (SELECT count(*) FROM devices) + (SELECT count(*) FROM api_tokens)`); n != 0 {
		t.Errorf("%d rows left", n)
	}
}

func TestBackupSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, dir := open(t)
		defer db.Close()
		boss := addUser(t, db, "a", "admin")
		settings := NewSettingsStore(db)
		b := NewBackups(db, dir, settings)
		ctx := context.Background()
		count := func(kind database.Kind) (n int) {
			all, err := b.List()
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range all {
				if x.Kind == kind {
					n++
				}
			}
			return n
		}
		step := func(d time.Duration, want int) {
			t.Helper()
			time.Sleep(d)
			if err := b.RunDue(ctx); err != nil {
				t.Fatal(err)
			}
			if got := count(database.KindScheduled); got != want {
				t.Fatalf("%d scheduled backups, want %d", got, want)
			}
		}
		set := func(interval, keep int64) {
			t.Helper()
			if _, err := settings.Patch(ctx, SettingsPatch{BackupIntervalHours: &interval, BackupKeep: &keep}, boss, ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := b.Create(ctx, boss, ""); err != nil {
			t.Fatal(err)
		}
		step(0, 1)
		step(23*time.Hour, 1)
		step(time.Hour, 2)
		set(1, 3)
		step(time.Hour, 3)
		step(time.Hour, 3)
		set(1, 1)
		step(time.Hour, 1)
		set(0, 1)
		newest := func() time.Time { all, _ := b.List(); return all[0].CreatedAt }
		before := newest()
		step(1000*time.Hour, 1)
		if !newest().Equal(before) {
			t.Error("a backup ran although the schedule is off")
		}
		if count(database.KindManual) != 1 {
			t.Error("the manual backup was pruned")
		}
	})
}

func TestBackupFailureIsRetriedLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, dir := open(t)
		defer db.Close()
		// A dangling link reads as a missing directory but cannot be created.
		broken := filepath.Join(filepath.Dir(dir), "broken")
		if err := os.Symlink("missing/target", broken); err != nil {
			t.Fatal(err)
		}
		b := NewBackups(db, broken, NewSettingsStore(db))
		if err := b.RunDue(context.Background()); err == nil {
			t.Fatal("no error")
		}
		b.dir = dir
		b.RunDue(context.Background())
		if all, _ := b.List(); len(all) != 0 {
			t.Error("retried at once")
		}
		time.Sleep(backupRetry)
		if err := b.RunDue(context.Background()); err != nil {
			t.Fatal(err)
		}
		if all, _ := b.List(); len(all) != 1 {
			t.Errorf("%d backups", len(all))
		}
	})
}

func TestUsageIsBoundedAndThrottled(t *testing.T) {
	db := openForTest(t)
	owner := addUser(t, db, "u", "user")
	tok, _, err := NewTokens(db).Create(t.Context(), owner, "cli", nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	u := NewUsage(db, slog.New(slog.NewTextHandler(&logs, nil)))
	u.maxRows = 10
	now := time.Now().UnixMilli()
	send := func(at int64, status int) {
		u.Record(APIRequest{At: at, TokenID: tok.ID, UserID: "u", Method: "GET", Route: "/r", Status: status})
	}
	flush := func() {
		t.Helper()
		if err := u.Flush(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	lastUsed := func() int64 { return scalar[int64](t, db, `SELECT last_used_at FROM api_tokens`) }
	send(now, 200)
	flush()
	send(now+1000, 403)
	flush()
	if lastUsed() != now {
		t.Error("last_used_at was not throttled")
	}
	send(now+lastUsedEvery.Milliseconds(), 200)
	flush()
	if lastUsed() != now+lastUsedEvery.Milliseconds() {
		t.Error("last_used_at was not updated")
	}
	s, err := u.Summary(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var requests, denied int64
	for _, d := range s.Days {
		requests, denied = requests+d.Requests, denied+d.Denied
	}
	if requests != 3 || denied != 1 || len(s.Recent) != 3 || *s.Recent[0].Username != "u" {
		t.Errorf("%+v", s)
	}
	for range usageQueue + 5 {
		send(now, 200)
	}
	flush()
	if n := scalar[int](t, db, `SELECT count(*) FROM api_requests`); n != 10 {
		t.Errorf("%d rows kept", n)
	}
	if !strings.Contains(logs.String(), "count=5") {
		t.Errorf("dropped records not reported: %s", logs.String())
	}
}

func TestUsageDaysOfOneUser(t *testing.T) {
	db := openForTest(t)
	u := NewUsage(db, slog.New(slog.DiscardHandler))
	now := time.Now()
	for _, r := range []APIRequest{
		{At: now.UnixMilli(), UserID: "a", Status: 200},
		{At: now.UnixMilli(), UserID: "a", Status: 429},
		{At: now.UnixMilli(), UserID: "b", Status: 200},
		{At: now.UnixMilli(), Status: 401},
		{At: now.AddDate(0, 0, -usageDays).UnixMilli(), UserID: "a", Status: 200},
	} {
		u.Record(r)
	}
	if err := u.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[string]UsageDay{"a": {Requests: 2, Denied: 1}, "b": {Requests: 1}, "": {Requests: 4, Denied: 2}} {
		want.Day = now.UTC().Format(time.DateOnly)
		days, err := u.Days(t.Context(), user)
		if err != nil || len(days) != 1 || days[0] != want {
			t.Errorf("%q: %+v %v", user, days, err)
		}
	}
	if days, err := u.Days(t.Context(), "c"); err != nil || days == nil || len(days) != 0 {
		t.Errorf("unknown user: %#v %v", days, err)
	}
}

func TestAnonymousRequestsKeepTokenUsage(t *testing.T) {
	db := openForTest(t)
	u := NewUsage(db, slog.New(slog.DiscardHandler))
	u.maxRows = 100
	u.Record(APIRequest{TokenID: "token", UserID: "u", Method: "GET", Route: "/r"})
	for range 500 {
		u.Record(APIRequest{Method: "GET", Route: "/r", Status: 403})
	}
	if err := u.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := scalar[int](t, db, `SELECT count(*) FROM api_requests WHERE token_id IS NOT NULL`); n != 1 {
		t.Errorf("%d token rows kept", n)
	}
	if n := scalar[int](t, db, `SELECT count(*) FROM api_requests WHERE token_id IS NULL`); n != 10 {
		t.Errorf("%d anonymous rows kept", n)
	}
}

func TestUsageRunFlushesOnStop(t *testing.T) {
	db := openForTest(t)
	u := NewUsage(db, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { u.Run(ctx); close(done) }()
	u.Record(APIRequest{Method: "GET", Route: "/r"})
	cancel()
	<-done
	if n := scalar[int](t, db, `SELECT count(*) FROM api_requests`); n != 1 {
		t.Errorf("%d rows", n)
	}
}

func TestRetention(t *testing.T) {
	db := openForTest(t)
	addUser(t, db, "u", "admin")
	addDevice(t, db, "old", "u")
	now := time.Now()
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	token := func(id string, device any, expires any) {
		exec(t, db, `INSERT INTO api_tokens (id, user_id, device_id, name, secret_hash, created_at, expires_at) VALUES (?, 'u', ?, 'n', x'', 0, ?)`, id, device, expires)
	}
	token("old", "old", ago(31*day))
	token("recent", nil, ago(day))
	token("forever", nil, nil)
	for _, at := range []int64{ago(400 * day), ago(100 * day), ago(day)} {
		exec(t, db, `INSERT INTO events (at, type, ip) VALUES (?, 'x', '')`, at)
		exec(t, db, `INSERT INTO api_requests (at, method, route, status, ip) VALUES (?, 'GET', '/r', 200, '')`, at)
	}
	if err := errors.Join(CleanCredentials(t.Context(), db), TrimHistory(t.Context(), db)); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"api_tokens": 2, "devices": 0, "events": 2, "api_requests": 1} {
		if n := scalar[int](t, db, `SELECT count(*) FROM `+table); n != want {
			t.Errorf("%s: %d rows, want %d", table, n, want)
		}
	}
}

func TestChangesNeedCurrentRights(t *testing.T) {
	db, dir := open(t)
	defer db.Close()
	boss := addUser(t, db, "boss", "admin")
	addUser(t, db, "other", "admin")
	addDevice(t, db, "d", "boss")
	exec(t, db, `UPDATE sessions SET device_id = 'd' WHERE id = 'boss'`)
	boss.DeviceID = "d"
	settings := NewSettingsStore(db)
	on := true
	changes := map[string]func() error{
		"user":  func() error { return UpdateUser(t.Context(), db, "boss", UserPatch{Disabled: new(bool)}, boss, "") },
		"token": func() error { _, _, err := NewTokens(db).Create(t.Context(), boss, "x", nil, nil, ""); return err },
		"settings": func() error {
			_, err := settings.Patch(t.Context(), SettingsPatch{RegistrationOpen: &on}, boss, "")
			return err
		},
		"invite": func() error { _, _, err := NewInvites(db).Create(t.Context(), boss, nil, ""); return err },
		"backup": func() error { return NewBackups(db, dir, settings).Create(t.Context(), boss, "") },
	}
	for _, loss := range []struct {
		take, give string
		want       error
	}{
		{`UPDATE users SET role = 'user' WHERE id = 'boss'`, `UPDATE users SET role = 'admin' WHERE id = 'boss'`, identity.ErrNotAdmin},
		{`UPDATE users SET disabled = 1 WHERE id = 'boss'`, `UPDATE users SET disabled = 0 WHERE id = 'boss'`, identity.ErrSignedOut},
		{`UPDATE sessions SET device_id = NULL`, `UPDATE sessions SET device_id = 'd' WHERE id = 'boss'`, identity.ErrDeviceRemoved},
		{`UPDATE sessions SET expires_at = 1`, `UPDATE sessions SET expires_at = 9000000000000`, identity.ErrSignedOut},
		{`DELETE FROM sessions WHERE id = 'boss'`, `SELECT 1`, identity.ErrSignedOut},
	} {
		exec(t, db, loss.take)
		for name, change := range changes {
			if err := change(); !errors.Is(err, loss.want) {
				t.Errorf("%s after %s: %v", name, loss.take, err)
			}
		}
		exec(t, db, loss.give)
	}
	if n := scalar[int](t, db, `SELECT count(*) FROM events`); n != 0 {
		t.Errorf("%d changes were made", n)
	}
}

func TestEventFloodKeepsOtherEvents(t *testing.T) {
	db := openForTest(t)
	addUser(t, db, "boss", "admin")
	flood := func(user any, kind string, n int) {
		exec(t, db, `WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?3)
			INSERT INTO events (at, user_id, type, ip) SELECT ?4, ?1, ?2, '' FROM i`, user, kind, n, time.Now().UnixMilli())
	}
	flood("boss", "settings_changed", 3)
	flood("boss", "login_failed", 100)
	flood(nil, "login_failed", 100)
	for _, kind := range []string{"node_deleted", "trash_emptied", "share_created", "share_revoked", "share_removed"} {
		flood("boss", kind, 100)
	}
	for _, id := range []string{"m1", "m2", "m3"} {
		addUser(t, db, id, "user")
		flood(id, "login_failed", 4)
		flood(id, "token_created", 100)
	}
	if err := trimHistory(t.Context(), db, 10, 25); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{
		`user_id = 'boss' AND type = 'settings_changed'`: 3,
		`user_id = 'boss' AND type = 'login_failed'`:     10,
		`user_id = 'boss'`:                             23,
		`user_id IS NULL`:                              10,
		`user_id = 'm3' AND type = 'token_created'`:    10,
		`user_id LIKE 'm_' AND type = 'token_created'`: 25,
		`user_id LIKE 'm_' AND type = 'login_failed'`:  12,
	} {
		if n := scalar[int](t, db, `SELECT count(*) FROM events WHERE `+query); n != want {
			t.Errorf("%s: %d, want %d", query, n, want)
		}
	}
}

func TestEventsPaging(t *testing.T) {
	db := openForTest(t)
	addUser(t, db, "u", "user")
	for i := range 5 {
		user := ""
		if i%2 == 0 {
			user = "u"
		}
		if err := Record(t.Context(), db, Event{UserID: user, Type: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	types := func(userID string, before int64, limit int) (out string) {
		list, err := Events(t.Context(), db, userID, before, limit)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range list {
			out += e.Type
		}
		return out
	}
	if a, b, c := types("", 0, 2), types("", 4, 9), types("u", 0, 9); a != "43" || b != "210" || c != "420" {
		t.Errorf("%s %s %s", a, b, c)
	}
}

func TestRefusingKeptTrashRestartsIt(t *testing.T) {
	db := openForTest(t)
	admin := addUser(t, db, "a", "admin")
	addUser(t, db, "u", "user")
	exec(t, db, `UPDATE users SET trash_days = 0 WHERE id = 'u'`)
	exec(t, db, `INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at, trashed_at)
		VALUES ('kept', 'u', 'folder', x'', x'', 0, 0, 5), ('other', 'a', 'folder', x'', x'', 0, 0, 5)`)
	no := false
	if _, err := NewSettingsStore(db).Patch(t.Context(), SettingsPatch{TrashNeverAllowed: &no}, admin, ""); err != nil {
		t.Fatal(err)
	}
	if days := scalar[int](t, db, `SELECT trash_days FROM users WHERE id = 'u'`); days != 90 {
		t.Errorf("trash days = %d", days)
	}
	if scalar[int64](t, db, `SELECT trashed_at FROM nodes WHERE id = 'kept'`) <= 5 || scalar[int64](t, db, `SELECT trashed_at FROM nodes WHERE id = 'other'`) != 5 {
		t.Error("the wrong trash was restarted")
	}
}
