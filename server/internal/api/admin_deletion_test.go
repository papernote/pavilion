package api

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pavilion/server/internal/accounts"
	"pavilion/server/internal/instance"
)

func (s *site) accounts() *accounts.Service {
	return accounts.NewService(s.db, s.store, s.settings, slog.New(slog.DiscardHandler))
}

func (s *site) runDeletions() {
	s.t.Helper()
	if err := s.accounts().RunDue(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
}

func deletionPath(id string) string { return "/admin/users/" + id + "/deletion" }

func (p *person) deletionOf(target *person) obj {
	return obj{"current_auth_key": p.authKey, "username": target.name}
}

func (p *person) schedule(target *person) {
	p.s.t.Helper()
	p.want(204, "POST", deletionPath(target.id), p.deletionOf(target))
}

func (s *site) due(target *person, ago time.Duration) {
	s.t.Helper()
	s.exec(`UPDATE account_deletions SET due_at = ? WHERE user_id = ? AND cancelled_at IS NULL`, in(-ago), target.id)
}

func (s *site) userExists(p *person) bool {
	return s.number(`SELECT count(*) FROM users WHERE id = ?`, p.id) == 1
}

func (s *site) promote(p *person) {
	s.t.Helper()
	s.exec(`UPDATE users SET role = 'admin' WHERE id = ?`, p.id)
}

// upload stores one file of a signed-in person.
func (p *person) upload(parent any) testFile {
	p.s.t.Helper()
	f := newTestFile(testID(), 100)
	p.startUpload(f, parent)
	p.want(200, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
	return f
}

func (p *person) startUpload(f testFile, parent any) {
	p.s.t.Helper()
	p.want(200, "POST", "/uploads", f.body(parent))
	r := p.request("PUT", "/uploads/"+f.content+"/chunks/0", nil)
	setChunk(r, f.records[0])
	if code, text := p.send(r); code != 204 {
		p.s.t.Fatalf("chunk = %d %s", code, text)
	}
}

func (s *site) wantCleanCheck() {
	s.t.Helper()
	s.checkCounters()
	report, err := instance.Check(s.t.Context(), filepath.Join(s.dir, "p.db"), s.store)
	if err != nil {
		s.t.Fatal(err)
	}
	if len(report.Missing)+len(report.Damaged)+len(report.Unreferenced)+len(report.Miscounted) != 0 {
		s.t.Fatalf("check = %+v", report)
	}
}

func TestDeletionRules(t *testing.T) {
	s := newSite(t)
	root, bob, eve := s.admin(), s.member("bob"), s.member("eve")
	path := deletionPath(bob.id)

	for _, caller := range []*webClient{s.browser(), bob.webClient} {
		code := "unauthorized"
		if caller == bob.webClient {
			code = "forbidden"
		}
		for _, method := range []string{"GET", "POST", "DELETE"} {
			caller.wantCode(code, method, deletionPath(eve.id), bob.deletionOf(eve))
		}
	}
	for code, change := range map[string]func(obj){
		"forbidden":   func(b obj) { b["current_auth_key"] = random32() },
		"bad_request": func(b obj) { b["username"] = "eve" },
	} {
		body := root.deletionOf(bob)
		change(body)
		root.wantCode(code, "POST", path, body)
	}
	root.wantCode("not_found", "POST", deletionPath(testID()), root.deletionOf(bob))
	root.wantCode("not_found", "GET", deletionPath(testID()), nil)
	root.wantCode("not_found", "DELETE", path, nil)
	root.wantCode("conflict", "POST", deletionPath(root.id), root.deletionOf(root))
	s.promote(eve)
	root.wantCode("conflict", "POST", deletionPath(eve.id), root.deletionOf(eve))
	if n := s.number(`SELECT count(*) FROM account_deletions`); n != 0 {
		t.Fatalf("%d deletions after refused requests", n)
	}

	root.schedule(&person{webClient: bob.webClient, id: bob.id, name: "BOB"})
	root.wantCode("conflict", "POST", path, root.deletionOf(bob))
	root.wantCode("conflict", "PATCH", "/admin/users/"+bob.id, obj{"role": "admin"})
	notice := bob.want(200, "GET", "/session", nil)["user"].(obj)["deletion"].(obj)
	if left := time.Until(time.UnixMilli(int64(notice["due_at"].(float64)))); notice["scheduled_by"] != "admin" || left < 13*testDay || left > 14*testDay {
		t.Fatalf("notice = %v", notice)
	}
	var listed any
	for _, u := range eve.want(200, "GET", "/admin/users", nil)["users"].([]any) {
		if u.(obj)["id"] == bob.id {
			listed = u.(obj)["deletion"]
		}
	}
	if fmt.Sprint(listed) != fmt.Sprint(notice) {
		t.Fatalf("another administrator sees %v", listed)
	}
	if n := eve.want(200, "GET", "/admin/status", nil)["scheduled_deletions"]; n != 1.0 {
		t.Fatalf("status = %v", n)
	}

	s.runDeletions()
	if !s.userExists(bob) {
		t.Fatal("deleted before the time")
	}
	eve.want(204, "DELETE", path, nil)
	eve.wantCode("not_found", "DELETE", path, nil)
	if bob.want(200, "GET", "/session", nil)["user"].(obj)["deletion"] != nil {
		t.Fatal("the notice stays after the deletion was cancelled")
	}
	s.runDeletions()
	if !s.userExists(bob) {
		t.Fatal("a cancelled deletion was run")
	}
	for kind, actor := range map[string]string{"account_deletion_scheduled": root.id, "account_deletion_cancelled": eve.id} {
		if n := s.number(`SELECT count(*) FROM events WHERE type = ? AND user_id = ? AND detail LIKE 'bob (user %'`, kind, actor); n != 1 {
			t.Errorf("%d events of type %s", n, kind)
		}
	}
}

func TestDeletionsPerDayAreLimited(t *testing.T) {
	s := newSite(t)
	root := s.admin()
	var admins []*person
	for i := range 3 {
		p := s.member(fmt.Sprintf("admin%d", i))
		s.promote(p)
		admins = append(admins, p)
	}
	var victims []*person
	for i := range 6 {
		victims = append(victims, s.member(fmt.Sprintf("victim%d", i)))
	}
	for _, v := range victims[:5] {
		root.schedule(v)
	}
	// Cancelling must not give a new attempt.
	root.want(204, "DELETE", deletionPath(victims[0].id), nil)
	root.wantCode("quota_exceeded", "POST", deletionPath(victims[0].id), root.deletionOf(victims[0]))
	for range 5 {
		admins[0].schedule(victims[0])
		admins[0].want(204, "DELETE", deletionPath(victims[0].id), nil)
	}
	admins[1].wantCode("quota_exceeded", "POST", deletionPath(victims[5].id), admins[1].deletionOf(victims[5]))
	s.exec(`UPDATE account_deletions SET scheduled_at = scheduled_at - ?`, testDay.Milliseconds()+1000)
	admins[1].schedule(victims[5])
}

func TestDeletionRemovesEverything(t *testing.T) {
	s := newSite(t)
	root, bob, eve := s.admin(), s.member("bob"), s.member("eve")
	folder := testID()
	bob.want(200, "POST", "/nodes", folderBody(folder, nil))
	trashed := bob.upload(folder)
	file, kept := bob.upload(folder), eve.upload(nil)
	bob.want(200, "POST", "/nodes/"+trashed.node+"/trash", nil)
	pending := newTestFile(testID(), 100)
	bob.startUpload(pending, nil)
	safe := bob.safe()
	block := bob.block(safe)
	bob.want(200, "PUT", "/safes/"+safe+"/index", indexBody(1, []string{block}, nil))
	bob.block(safe)
	bob.want(200, "POST", "/shares", shareBody(file, eve.id, nil))
	bob.want(200, "POST", "/shares", shareBody(file, "", nil))
	eve.want(200, "POST", "/shares", shareBody(kept, bob.id, nil))
	eve.want(200, "POST", "/shares", shareBody(kept, root.id, nil))
	bob.want(200, "POST", "/tokens", obj{"name": "cli", "scopes": []string{"files:read"}})
	s.exec(`INSERT INTO passkeys (id, user_id, name, credential, created_at) VALUES ('p', ?, '', '{}', 0)`, bob.id)
	s.exec(`INSERT INTO recovery_tokens (token_hash, user_id, expires_at) VALUES (x'01', ?, 1 << 60)`, bob.id)
	s.exec(`INSERT INTO invites (id, code_hash, created_by, created_at, used_by) VALUES ('made', x'01', ?1, 0, ?2), ('used', x'02', ?3, 0, ?1), ('other', x'03', ?3, 0, ?2)`, bob.id, eve.id, root.id)
	s.exec(`INSERT INTO api_requests (at, user_id, method, route, status, ip) VALUES (0, ?, '', '', 200, '')`, bob.id)
	// A content without a node must not stop the deletion.
	stray := bob.upload(nil)
	s.exec(`DELETE FROM nodes WHERE id = ?`, stray.node)

	if loss := root.want(200, "GET", deletionPath(bob.id), nil); loss["files"] != 2.0 || loss["folders"] != 1.0 || loss["vaults"] != 1.0 || loss["used_bytes"] == 0.0 {
		t.Fatalf("loss = %v", loss)
	}

	// Every reference to users must be covered by this test, also in tables that are added later.
	rows, err := s.db.Read().Query(`SELECT m.name, f."from" FROM sqlite_schema m JOIN pragma_foreign_key_list(m.name) f WHERE m.type = 'table' AND f."table" = 'users'`)
	if err != nil {
		t.Fatal(err)
	}
	var references []string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		references = append(references, table+" WHERE "+column)
	}
	rows.Close()
	references = append(references, "api_requests WHERE user_id")
	if len(references) < 15 {
		t.Fatalf("references = %v", references)
	}
	for _, r := range references {
		if s.number(`SELECT count(*) FROM `+r+` = ?`, bob.id) == 0 {
			t.Errorf("the test has no row for %s", r)
		}
	}

	root.schedule(bob)
	s.due(bob, time.Minute)
	s.runDeletions()
	for _, r := range references {
		if n := s.number(`SELECT count(*) FROM `+r+` = ?`, bob.id); n != 0 {
			t.Errorf("%d rows left in %s", n, r)
		}
	}
	if s.userExists(bob) || !s.userExists(eve) {
		t.Fatal("the wrong accounts are left")
	}
	for _, id := range []string{file.content, trashed.content, stray.content, block} {
		if s.store.HasObject(id) {
			t.Errorf("content %s is still on disk", id)
		}
	}
	bob.wantCode("unauthorized", "GET", "/session", nil)
	if len(eve.want(200, "GET", "/shares", nil)["shares"].([]any)) != 1 || s.number(`SELECT count(*) FROM invites`) != 1 {
		t.Error("something of another user was removed")
	}
	if code, body := eve.send(eve.request("GET", kept.chunk(0), nil)); code != 200 || body != string(kept.records[0]) {
		t.Errorf("file of another user = %d", code)
	}
	s.wantCleanCheck()

	var seen []string
	for _, e := range root.want(200, "GET", "/admin/events", nil)["events"].([]any) {
		if e := e.(obj); e["user_id"] == bob.id {
			seen = append(seen, e["type"].(string))
			if e["username"] != "bob" {
				t.Errorf("event without a name: %v", e)
			}
		}
	}
	if !slices.Contains(seen, "account_deleted") || !slices.Contains(seen, "register") {
		t.Errorf("events = %v", seen)
	}

	// The name is free again, but the ID is not, because it would bring the old events back.
	s.member("bob")
	thief := s.person("thief")
	thief.registration["user_id"] = bob.id
	thief.wantCode("conflict", "POST", "/auth/register", thief.registration)
}

func TestDeletionChecksAgainAndResumes(t *testing.T) {
	s := newSite(t)
	root, bob, eve := s.admin(), s.member("bob"), s.member("eve")
	f := bob.upload(nil)
	root.schedule(bob)
	s.due(bob, time.Minute)
	s.exec(`UPDATE users SET role = 'admin' WHERE id = ?`, bob.id)
	s.runDeletions()
	if !s.userExists(bob) || s.number(`SELECT count(*) FROM account_deletions WHERE cancelled_at IS NULL`) != 0 {
		t.Fatal("an administrator was not protected")
	}
	s.exec(`UPDATE users SET role = 'user' WHERE id = ?`, bob.id)

	root.schedule(bob)
	s.due(bob, 2*testDay)
	s.runDeletions()
	if !s.userExists(bob) || s.number(`SELECT count(*) FROM account_deletions WHERE cancelled_at IS NULL AND due_at > ?`, in(2*testDay)) != 1 {
		t.Fatal("a missed deletion was not postponed")
	}

	// A row that nothing removes stands for any interruption after the start.
	s.due(bob, time.Minute)
	s.exec(`CREATE TABLE blocker (user_id TEXT REFERENCES users(id))`)
	s.exec(`INSERT INTO blocker VALUES (?)`, bob.id)
	if err := s.accounts().RunDue(t.Context()); err == nil {
		t.Fatal("the account was deleted although something refers to it")
	}
	if !s.userExists(bob) || s.store.HasObject(f.content) {
		t.Fatal("unexpected state after the interruption")
	}
	root.wantCode("conflict", "DELETE", deletionPath(bob.id), nil)
	root.wantCode("conflict", "PATCH", "/admin/users/"+bob.id, obj{"disabled": false})
	bob.wantCode("unauthorized", "GET", "/session", nil)
	s.browser().wantCode("unauthorized", "POST", "/auth/login", bob.credentials())
	s.exec(`DROP TABLE blocker`)
	s.runDeletions()
	s.runDeletions()
	if s.userExists(bob) || !s.userExists(eve) || s.number(`SELECT count(*) FROM events WHERE type = 'account_deleted'`) != 1 {
		t.Fatal("the deletion was not finished once")
	}
	s.wantCleanCheck()
}

func TestLargeDeletionBlocksNobody(t *testing.T) {
	const nodes = 20_000
	s := newSite(t)
	root, bob, eve := s.admin(), s.member("bob"), s.member("eve")
	s.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?2)
		INSERT INTO contents (id, user_id, encrypted_size, chunk_size, chunk_count, created_at) SELECT printf('%032x', i), ?1, 128, 65536, 1, 0 FROM n`, bob.id, nodes)
	s.exec(`INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, content_id, content_key_envelope, manifest_envelope, created_at, updated_at)
		SELECT id, user_id, 'file', x'00', x'00', id, x'00', x'00', 0, 0 FROM contents`)
	root.schedule(bob)
	s.due(bob, time.Minute)

	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.accounts().RunDue(ctx) }()
	for s.number(`SELECT count(*) FROM nodes`) == nodes {
		time.Sleep(time.Millisecond)
	}
	var slowest time.Duration
	writes := 0
	for s.number(`SELECT count(*) FROM nodes WHERE user_id = ?`, bob.id) > nodes/2 {
		began := time.Now()
		eve.want(200, "POST", "/nodes", folderBody(testID(), nil))
		slowest = max(slowest, time.Since(began))
		writes++
	}
	// Shutting down in the middle must not wait for the rest.
	stop()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("interrupted run = %v", err)
	}
	t.Logf("%d writes, slowest %s", writes, slowest)
	if writes == 0 || slowest > 5*time.Second {
		t.Fatalf("%d writes of another user, slowest %s", writes, slowest)
	}
	s.runDeletions()
	if s.userExists(bob) || s.number(`SELECT count(*) FROM nodes WHERE user_id = ?`, eve.id) != int64(writes) {
		t.Fatal("wrong rows left")
	}
	s.wantCleanCheck()
}
