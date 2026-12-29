package api

import (
	"database/sql"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/database"
	"pavilion/server/internal/storage"
)

func TestRefusedCommitIsUndone(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	next := newTestFile(f.node, 100)
	c.send(u, next, nil)
	path := "/uploads/" + next.content
	c.want(409, u, "POST", path+"/commit", next.commit(7))
	if c.store.HasObject(next.content) {
		t.Fatal("a refused commit left an object")
	}
	c.want(200, u, "POST", path+"/commit", next.commit(1))
}

func TestInterruptedDeletionIsRetried(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f, reused, newer, unread := c.file(u, nil), c.file(u, nil), c.file(u, nil), c.file(u, nil)
	timeOf := func(id string) int64 {
		at, err := c.store.ObjectTime(id)
		if err != nil {
			t.Fatal(err)
		}
		return at.UnixNano()
	}
	release := func(id string, objectTime int64) {
		c.exec(`INSERT INTO released_contents VALUES (?, ?)`, id, objectTime)
	}
	// A crash after the transaction leaves the row and the files.
	for _, x := range []testFile{f, newer, unread} {
		c.exec(`DELETE FROM nodes WHERE id = ?`, x.node)
		c.exec(`DELETE FROM contents WHERE id = ?`, x.content)
	}
	release(f.content, timeOf(f.content))
	release(reused.content, timeOf(reused.content))
	release(newer.content, timeOf(newer.content)-1)
	release(unread.content, 0)
	c.want(409, u, "POST", "/uploads", newTestFileWithID(f.content).body(nil))

	if err := c.service().PurgeReleased(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.store.HasObject(f.content) || c.store.HasObject(unread.content) {
		t.Error("the deletion was not finished")
	}
	if !c.store.HasObject(reused.content) {
		t.Error("a referenced content was deleted")
	}
	if !c.store.HasObject(newer.content) {
		t.Error("another object with the same ID was deleted")
	}
	if n := c.count(`SELECT count(*) FROM released_contents WHERE id = ?`, newer.content); n != 1 || c.store.FirstKept(newer.content) {
		t.Errorf("%d rows for the kept object", n)
	}
	c.exec(`DELETE FROM released_contents WHERE id = ?`, newer.content)
	if n := c.count(`SELECT count(*) FROM released_contents`); n != 0 {
		t.Errorf("%d rows left", n)
	}

	// The ID is free again, and a stale row cannot harm the new content.
	again := newTestFileWithID(f.content)
	release(f.content, 1)
	c.send(u, again, nil)
	if err := c.service().PurgeReleased(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.want(200, u, "POST", "/uploads/"+again.content+"/commit", again.commit(nil))
	c.want(200, u, "GET", again.chunk(0), nil)
}

func TestDeletionIgnoresTheClock(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f, replaced := c.file(u, nil), c.file(u, nil)
	future := time.Now().Add(time.Hour)
	for _, id := range []string{f.content, replaced.content} {
		if err := os.Chtimes(filepath.Join(c.objects, id[:2], id[2:4], id), future, future); err != nil {
			t.Fatal(err)
		}
	}
	c.want(200, u, "POST", "/nodes/"+f.node+"/trash", nil)
	c.want(204, u, "DELETE", "/nodes/"+f.node, nil)
	next := newTestFile(replaced.node, 100)
	c.send(u, next, nil)
	c.want(200, u, "POST", "/uploads/"+next.content+"/commit", next.commit(1))
	if c.store.HasObject(f.content) || c.store.HasObject(replaced.content) {
		t.Error("an object from a time when the clock was ahead stays")
	}
	if n := c.count(`SELECT count(*) FROM released_contents`); n != 0 {
		t.Errorf("%d rows left", n)
	}
}

func newTestFileWithID(content string) testFile {
	f := newTestFile(testID(), 100)
	f.content = content
	return f
}

func TestFailedDeletionKeepsItsRow(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	if err := c.store.SetInstance(testID()); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(c.objects, ".pavilion-instance")
	if err := os.Rename(marker, marker+".away"); err != nil {
		t.Fatal(err)
	}
	c.want(200, u, "POST", "/nodes/"+f.node+"/trash", nil)
	c.want(204, u, "DELETE", "/nodes/"+f.node, nil)
	if n := c.count(`SELECT count(*) FROM released_contents`); n != 1 || !c.store.HasObject(f.content) {
		t.Fatalf("%d rows while the disk is away", n)
	}
	if err := os.Rename(marker+".away", marker); err != nil {
		t.Fatal(err)
	}
	if err := c.service().PurgeReleased(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := c.count(`SELECT count(*) FROM released_contents`); n != 0 || c.store.HasObject(f.content) {
		t.Fatalf("%d rows after the retry", n)
	}
}

// reopen continues with another database file, like a restore or a disk snapshot does.
func (c *cloud) reopen(file string) {
	c.t.Helper()
	dir := filepath.Dir(c.objects)
	path := filepath.Join(dir, "db")
	c.db.Close()
	for _, suffix := range []string{"-wal", "-shm"} {
		os.Remove(path + suffix)
	}
	data, err := os.ReadFile(file)
	if err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	if err != nil {
		c.t.Fatal(err)
	}
	db, err := database.Open(c.t.Context(), path, filepath.Join(dir, "backups"))
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { db.Close() })
	c.db, c.settings = db, admin.NewSettingsStore(db)
	c.serve()
}

// TestJobsNeverDeleteKnownObjects moves between database versions at random and only accepts deletions by the user.
func TestJobsNeverDeleteKnownObjects(t *testing.T) {
	seed := rand.Uint64()
	t.Log("seed", seed)
	rnd := rand.New(rand.NewPCG(seed, 0))
	c := newCloud(t)
	u := c.user("anna")
	var versions []string
	backups := t.TempDir()
	keep := func() {
		b, err := c.db.Backup(t.Context(), backups, database.KindManual)
		if err != nil {
			t.Fatal(err)
		}
		versions = append(versions, filepath.Join(backups, b.Name))
	}
	keep()

	contents := func() map[string]bool {
		rows, err := c.db.Read().Query(`SELECT id FROM contents`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]bool{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			out[id] = true
		}
		return out
	}
	objects := func() map[string]bool {
		out := map[string]bool{}
		if err := c.store.Objects(func(id string) bool { out[id] = true; return true }); err != nil {
			t.Fatal(err)
		}
		return out
	}
	pick := func(query string) string {
		var id string
		err := c.db.Read().QueryRow(query + ` ORDER BY random() LIMIT 1`).Scan(&id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		return id
	}
	const live = `SELECT id FROM nodes WHERE trashed_at IS NULL`
	open := map[string]testFile{}
	jobs := func() {
		if err := errors.Join(c.service().Expire(t.Context()), c.service().Sweep(t.Context()), c.service().PurgeReleased(t.Context()), c.store.CleanTemp()); err != nil {
			t.Fatal(err)
		}
	}
	asUser := map[string]func(){
		"upload": func() { c.file(u, nil) },
		"start": func() {
			f := newTestFile(testID(), 100)
			c.send(u, f, nil)
			open[f.content] = f
		},
		"finish": func() {
			if f, ok := open[pick(`SELECT content_id FROM uploads`)]; ok {
				c.call(u, "POST", "/uploads/"+f.content+"/commit", f.commit(nil))
			}
		},
		"resume with another record": func() {
			if id := pick(`SELECT content_id FROM uploads`); id != "" {
				c.put(u, id, 0, newTestFile("", 100).records[0])
			}
		},
		"cancel": func() {
			if id := pick(`SELECT content_id FROM uploads`); id != "" {
				c.want(204, u, "DELETE", "/uploads/"+id, nil)
			}
		},
		"replace": func() {
			if id := pick(live); id != "" {
				f := newTestFile(id, 100)
				c.send(u, f, nil)
				c.want(200, u, "POST", "/uploads/"+f.content+"/commit", f.commit(c.count(`SELECT revision FROM nodes WHERE id = ?`, id)))
			}
		},
		"copy": func() {
			if id := pick(live); id != "" {
				content := c.want(200, u, "GET", "/nodes/"+id, nil)["content"].(obj)["id"].(string)
				c.want(200, u, "POST", "/nodes/"+id+"/copy", copyBody(testFile{node: id, content: content}, nil))
			}
		},
		"delete": func() {
			if id := pick(live); id != "" {
				c.want(200, u, "POST", "/nodes/"+id+"/trash", nil)
				c.want(204, u, "DELETE", "/nodes/"+id, nil)
			}
		},
	}
	asSystem := map[string]func(){
		"jobs":           jobs,
		"keep a version": keep,
		"go to another version": func() {
			if rnd.IntN(2) == 0 {
				keep()
			}
			c.reopen(versions[rnd.IntN(len(versions))])
			jobs()
		},
		"expire": func() {
			c.exec(`UPDATE uploads SET expires_at = 1 WHERE random() % 2 = 0`)
			jobs()
		},
		"crash during commit": func() {
			if f, ok := open[pick(`SELECT content_id FROM uploads`)]; ok {
				if err := c.store.Commit(f.content, []int64{100}); err != nil && !errors.Is(err, storage.ErrNotFound) {
					t.Fatal(err)
				}
			}
		},
		"age everything": func() {
			past := time.Now().Add(-48 * time.Hour)
			dirs, _ := filepath.Glob(filepath.Join(c.objects, "??", "??", "*"))
			more, _ := filepath.Glob(filepath.Join(c.uploads, "*"))
			for _, dir := range append(dirs, more...) {
				if err := os.Chtimes(dir, past, past); err != nil {
					t.Fatal(err)
				}
			}
		},
	}
	names := []string{"upload", "upload", "start", "start", "finish", "resume with another record", "cancel", "replace", "copy", "delete",
		"jobs", "keep a version", "go to another version", "go to another version", "expire", "crash during commit", "age everything"}

	deleted := map[string]bool{}
	for i := range 400 {
		name := names[rnd.IntN(len(names))]
		before, listed := objects(), contents()
		if step, ok := asUser[name]; ok {
			step()
			now := contents()
			for id := range listed {
				if !now[id] {
					deleted[id] = true
				}
			}
		} else {
			asSystem[name]()
		}
		after := objects()
		for id := range before {
			if !after[id] && !deleted[id] {
				t.Fatalf("step %d (%s) removed content %s, which no user deleted", i, name, id)
			}
		}
	}
	if len(deleted) == 0 || len(versions) < 5 {
		t.Fatal("the mix did nothing")
	}
}
