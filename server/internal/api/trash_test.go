package api

import (
	"context"
	"testing"
	"time"

	"pavilion/server/internal/files"
	"pavilion/server/internal/folders"
	"pavilion/server/internal/instance"
	"pavilion/server/internal/users"
)

const testDay = 24 * time.Hour

func (c *cloud) folders() *folders.Service { return folders.NewService(c.db, c.store, c.log) }

// trashedFor moves a node to the trash as if that had happened some time ago.
func (c *cloud) trashedFor(u testCaller, id string, age time.Duration) {
	c.t.Helper()
	c.want(200, u, "POST", "/nodes/"+id+"/trash", nil)
	c.exec(`UPDATE nodes SET trashed_at = ? WHERE id = ?`, in(-age), id)
}

// wantConsistent checks that nothing is lost, left behind or counted wrong.
func (c *cloud) wantConsistent() {
	c.t.Helper()
	counts, err := files.Recount(c.t.Context(), c.db.Read())
	if err != nil {
		c.t.Fatal(err)
	}
	for _, n := range counts {
		if !n.Correct() {
			c.t.Errorf("miscounted: %+v", n)
		}
	}
	report, err := instance.Check(c.t.Context(), c.path, c.store)
	if err != nil {
		c.t.Fatal(err)
	}
	if len(report.Missing)+len(report.Damaged)+len(report.Unreferenced) != 0 {
		c.t.Errorf("check = %+v", report)
	}
}

func TestTrashDays(t *testing.T) {
	c := newCloud(t)
	u, other := c.user("anna"), c.user("bob")
	folder := c.folder(u, nil)
	c.file(u, folder)
	c.file(u, c.folder(u, folder))
	single, recent := c.file(u, nil), c.file(u, nil)
	c.trashedFor(u, folder, 10*testDay)
	c.trashedFor(u, single.node, 2*testDay)
	c.trashedFor(u, recent.node, time.Hour)

	for _, tc := range []struct {
		caller testCaller
		days   string
		want   float64
	}{{u, "1", 5}, {u, "7", 4}, {u, "30", 0}, {other, "1", 0}} {
		if got := c.want(200, tc.caller, "GET", "/trash/cleanup?days="+tc.days, nil)["items"]; got != tc.want {
			t.Errorf("%s days = %v items, want %v", tc.days, got, tc.want)
		}
	}
	for _, days := range []string{"", "2", "-1", "x"} {
		c.want(400, u, "GET", "/trash/cleanup?days="+days, nil)
	}
	c.want(400, u, "POST", "/trash/cleanup", obj{"days": 365, "items": 0})
	c.want(401, testCaller{}, "GET", "/trash/cleanup?days=1", nil)
	c.want(401, testCaller{}, "POST", "/trash/cleanup", obj{"days": 1, "items": 9})

	days := func() int64 { return c.count(`SELECT trash_days FROM users WHERE id = ?`, u.id) }
	if days() != 30 {
		t.Fatalf("default = %d days", days())
	}
	c.want(409, u, "POST", "/trash/cleanup", obj{"days": 7, "items": 3})
	if days() != 30 {
		t.Fatal("a refused change was stored")
	}
	c.want(204, u, "POST", "/trash/cleanup", obj{"days": 7, "items": 4})
	c.want(204, u, "POST", "/trash/cleanup", obj{"days": 90, "items": 0})
	if days() != 90 || c.count(`SELECT trash_days FROM users WHERE id = ?`, other.id) != 30 {
		t.Fatal("the wrong setting was stored")
	}
	if n := c.count(`SELECT count(*) FROM events WHERE type = 'trash_days_changed' AND user_id = ?`, u.id); n != 2 {
		t.Fatalf("%d events", n)
	}
}

func TestTrashExpires(t *testing.T) {
	c := newCloud(t)
	u, short, disabled, bob := c.user("anna"), c.user("short"), c.user("disabled"), c.user("bob")
	c.exec(`UPDATE users SET trash_days = 1 WHERE id = ?`, short.id)
	kept := c.file(u, nil)
	folder := c.folder(u, nil)
	old, copied := c.file(u, folder), c.file(u, folder)
	twin := copyBody(copied, nil)
	c.want(200, u, "POST", "/nodes/"+copied.node+"/copy", twin)
	body := shareBody(old, bob.id, nil)
	body["items"] = shareItems(folder, old.node)
	c.want(200, u, "POST", "/shares", body)
	recent, hidden := c.file(u, nil), c.folder(u, nil)
	inner := c.file(u, hidden)
	c.trashedFor(u, folder, 31*testDay)
	c.trashedFor(u, recent.node, 29*testDay)
	// Trashed on its own before its folder, so its own time counts.
	c.trashedFor(u, inner.node, 40*testDay)
	c.trashedFor(u, hidden, testDay)
	quick, slow := c.file(short, nil), c.file(disabled, nil)
	c.trashedFor(short, quick.node, 25*time.Hour)
	c.trashedFor(disabled, slow.node, 400*testDay)
	c.exec(`UPDATE users SET disabled = 1 WHERE id = ?`, disabled.id)

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.folders().ExpireTrash(cancelled); err == nil {
		t.Fatal("a cancelled run reports success")
	}
	for range 2 {
		if err := c.folders().ExpireTrash(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	c.wantIDs(u, "view=all", kept.node, twin["id"].(string))
	c.wantIDs(u, "view=trash", recent.node, hidden)
	c.wantIDs(short, "view=trash")
	c.wantIDs(disabled, "view=trash", slow.node)
	for _, f := range []testFile{old, inner, quick} {
		if c.store.HasObject(f.content) {
			t.Error("the content of an expired file is still on disk")
		}
	}
	if !c.store.HasObject(copied.content) {
		t.Error("the copy lost its content")
	}
	if n := c.count(`SELECT (SELECT count(*) FROM shares) + (SELECT count(*) FROM share_items)`); n != 0 {
		t.Errorf("%d rows of shares left", n)
	}
	if n := c.count(`SELECT count(*) FROM events WHERE type = 'trash_expired'`); n != 2 {
		t.Errorf("%d events", n)
	}
	c.wantConsistent()
}

func TestTrashKeptForever(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f := c.file(u, nil)
	c.trashedFor(u, f.node, 400*testDay)
	c.want(204, u, "POST", "/trash/cleanup", obj{"days": 0, "items": 0})
	if err := c.folders().ExpireTrash(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.wantIDs(u, "view=trash", f.node)
	c.want(409, u, "POST", "/trash/cleanup", obj{"days": 90, "items": 0})
	c.want(204, u, "POST", "/trash/cleanup", obj{"days": 90, "items": 1})

	c.exec(`INSERT INTO settings (key, value) VALUES ('settings', '{"trash_never_allowed":false}')`)
	c.want(400, u, "POST", "/trash/cleanup", obj{"days": 0, "items": 0})
}

func TestTrashCountsPartlyTowardsQuota(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	f, copied := c.file(u, c.folder(u, nil)), c.file(u, nil)
	c.want(200, u, "POST", "/nodes/"+copied.node+"/copy", copyBody(copied, nil))
	charged := func() int64 {
		t.Helper()
		user, err := users.Get(t.Context(), c.db.Read(), u.id)
		if err != nil {
			t.Fatal(err)
		}
		return user.UsedBytes
	}
	full := c.used(u)
	c.trashedFor(u, f.node, 0)
	c.trashedFor(u, copied.node, 0)
	if charged() != full {
		t.Fatalf("by default the trash counts in full: %d of %d", charged(), full)
	}
	c.exec(`INSERT INTO settings (key, value) VALUES ('settings', '{"trash_quota_percent":0}')`)
	free := full - charged()
	// The shared content still counts, because one copy of it is live.
	if free <= 4096 || free >= 2*4096 {
		t.Fatalf("%d bytes are free", free)
	}

	c.exec(`UPDATE users SET quota_bytes = ?`, charged()+1500)
	c.folder(u, nil)
	if r := c.call(u, "POST", "/nodes/"+f.node+"/restore", nil); r.code() != "quota_exceeded" {
		t.Fatalf("restore = %d %s", r.status, r.body)
	}
	c.exec(`UPDATE users SET quota_bytes = 0`)
	c.want(200, u, "POST", "/nodes/"+f.node+"/restore", nil)
	c.wantConsistent()
}
