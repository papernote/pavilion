package api

import (
	"fmt"
	"slices"
	"testing"

	"pavilion/server/internal/files"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/sharing"
)

// updatingShare shares the given items so that what is added to their folders later follows.
func (c *cloud) updatingShare(u testCaller, recipient string, nodes ...string) string {
	c.t.Helper()
	body := shareBody(testFile{node: nodes[0]}, recipient, nil)
	body["items"], body["owner_envelope"], body["vault_version"] = shareItems(nodes...), symmetric(32), 1
	if s := c.want(200, u, "POST", "/shares", body); s["updates"] != true {
		c.t.Fatalf("share = %v", s)
	}
	return body["id"].(string)
}

// missing returns the items that a client still has to add, in the order of the server.
func (c *cloud) missing(u testCaller, share string) (ids []string, total int) {
	c.t.Helper()
	for _, s := range c.want(200, u, "GET", "/shares/incomplete", nil)["shares"].([]any) {
		if s := s.(obj); s["id"] == share {
			for _, item := range s["items"].([]any) {
				ids = append(ids, item.(obj)["node_id"].(string))
			}
			return ids, int(s["missing"].(float64))
		}
	}
	c.t.Fatalf("share %s is not listed", share)
	return nil, 0
}

func (c *cloud) complete(u testCaller, share string) {
	c.t.Helper()
	if ids, _ := c.missing(u, share); len(ids) > 0 {
		c.want(200, u, "POST", "/shares/"+share+"/items", obj{"items": shareItems(ids...)})
	}
}

func (c *cloud) received(u testCaller, share string) []string {
	c.t.Helper()
	var out []string
	for _, item := range c.want(200, u, "GET", "/shares/"+share, nil)["items"].([]any) {
		out = append(out, item.(obj)["node_id"].(string))
	}
	return out
}

func (c *cloud) wantReceived(u testCaller, share, when string, nodes ...string) {
	c.t.Helper()
	got := c.received(u, share)
	slices.Sort(got)
	slices.Sort(nodes)
	if !slices.Equal(got, nodes) {
		c.t.Fatalf("%s: %d items are shared, want %d", when, len(got), len(nodes))
	}
}

func (c *cloud) move(u testCaller, node string, parent any) {
	c.t.Helper()
	revision := c.want(200, u, "GET", "/nodes/"+node, nil)["revision"]
	c.want(200, u, "PATCH", "/nodes/"+node, obj{"revision": revision, "parent_id": parent})
}

func TestUpdatingShare(t *testing.T) {
	c := newCloud(t)
	u, bob, eve := c.user("anna"), c.user("bob"), c.user("eve")
	folder, elsewhere := c.folder(u, nil), c.folder(u, nil)
	first := c.file(u, folder)
	share := c.updatingShare(u, bob.id, folder, first.node)
	c.wantReceived(bob, share, "at the start", folder, first.node)

	inner := c.folder(u, folder)
	deep := c.file(u, inner)
	outside := c.file(u, elsewhere)
	if ids, total := c.missing(u, share); total != 2 || !slices.Equal(ids, []string{inner, deep.node}) {
		t.Fatalf("missing = %v, %d", ids, total)
	}
	c.wantReceived(bob, share, "before the owner's client adds the keys", folder, first.node)

	add := func(status int, who testCaller, nodes ...string) any {
		t.Helper()
		return c.want(status, who, "POST", "/shares/"+share+"/items", obj{"items": shareItems(nodes...)})["added"]
	}
	foreign := c.file(eve, nil)
	if added := add(200, u, outside.node, elsewhere, foreign.node, testID(), deep.node); added != 0.0 {
		t.Fatalf("%v items that do not belong into the share were added", added)
	}
	add(404, bob, inner)
	add(404, eve, foreign.node)
	c.want(401, testCaller{}, "POST", "/shares/"+share+"/items", obj{"items": shareItems(inner)})
	c.want(400, u, "POST", "/shares/"+share+"/items", obj{"items": []obj{}})
	if added := add(200, u, inner, deep.node); added != 2.0 {
		t.Fatalf("added = %v", added)
	}
	if added := add(200, u, inner, deep.node); added != 0.0 {
		t.Fatalf("repeated = %v", added)
	}
	c.wantReceived(bob, share, "after adding", folder, first.node, inner, deep.node)
	if _, total := c.missing(u, share); total != 0 {
		t.Fatalf("%d are still missing", total)
	}

	c.move(u, outside.node, inner)
	copied := testID()
	c.want(200, u, "POST", "/nodes/"+first.node+"/copy", obj{"id": copied, "parent_id": folder, "content_id": first.content, "vault_version": 1,
		"key_envelope": symmetric(32), "meta_envelope": symmetric(256), "content_key_envelope": symmetric(32)})
	c.complete(u, share)
	c.wantReceived(bob, share, "after moving in and copying", folder, first.node, inner, deep.node, outside.node, copied)

	c.move(u, inner, elsewhere)
	c.wantReceived(bob, share, "after moving a folder out", folder, first.node, copied)
	c.want(404, bob, "GET", "/shares/"+share+"/nodes/"+deep.node+"/chunks/0?content="+deep.content, nil)
	c.move(u, inner, folder)
	c.complete(u, share)
	c.want(200, u, "POST", "/nodes/"+inner+"/trash", nil)
	if n := c.count(`SELECT count(*) FROM share_items WHERE share_id = ?`, share); n != 3 {
		t.Fatalf("%d items stay in the share after trashing a folder", n)
	}
	if _, total := c.missing(u, share); total != 0 {
		t.Fatal("trashed items are offered")
	}
	c.want(200, u, "POST", "/nodes/"+inner+"/restore", nil)
	c.complete(u, share)
	c.wantReceived(bob, share, "after restoring", folder, first.node, inner, deep.node, outside.node, copied)

	c.move(u, folder, elsewhere)
	c.wantReceived(bob, share, "after moving the shared folder itself", folder, first.node, inner, deep.node, outside.node, copied)
	c.want(200, u, "POST", "/nodes/"+elsewhere+"/trash", nil)
	c.want(404, bob, "GET", "/shares/"+share, nil)
	if _, total := c.missing(u, share); total != 0 {
		t.Fatal("items of a trashed folder are offered")
	}
	c.want(200, u, "POST", "/nodes/"+elsewhere+"/restore", nil)
	c.wantReceived(bob, share, "after restoring the shared folder", folder, first.node, inner, deep.node, outside.node, copied)

	c.want(404, bob, "DELETE", "/shares/"+share+"/updates", nil)
	c.want(404, eve, "DELETE", "/shares/"+share+"/updates", nil)
	c.want(204, u, "DELETE", "/shares/"+share+"/updates", nil)
	c.want(404, u, "DELETE", "/shares/"+share+"/updates", nil)
	added := c.file(u, folder)
	add(404, u, added.node)
	if list := c.want(200, u, "GET", "/shares/incomplete", nil)["shares"].([]any); len(list) != 0 {
		t.Fatalf("still updates: %v", list)
	}
	if s := c.want(200, u, "GET", "/shares", nil)["shares"].([]any)[0].(obj); s["updates"] != nil {
		t.Fatalf("share = %v", s)
	}
	c.wantReceived(bob, share, "after turning updates off", folder, first.node, inner, deep.node, outside.node, copied)
	if n := c.count(`SELECT count(*) FROM events WHERE type = 'share_updates_stopped' AND user_id = ?`, u.id); n != 1 {
		t.Fatalf("%d events", n)
	}
	counts, err := files.Recount(t.Context(), c.db.Read())
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range counts {
		if !count.Correct() {
			t.Errorf("storage use = %+v", count)
		}
	}
}

func TestUpdatingShareOfPickedItems(t *testing.T) {
	c := newCloud(t)
	u, bob := c.user("anna"), c.user("bob")
	one, two, private := c.folder(u, nil), c.folder(u, nil), c.folder(u, nil)
	single := c.file(u, nil)
	share := c.updatingShare(u, bob.id, one, two, single.node)
	inside := c.folder(u, one)
	file := c.file(u, inside)
	c.complete(u, share)

	c.move(u, inside, two)
	c.wantReceived(bob, share, "after moving between shared folders", one, two, single.node, inside, file.node)
	c.move(u, single.node, inside)
	c.move(u, inside, private)
	c.wantReceived(bob, share, "a picked file stays shared wherever it is", one, two, single.node)

	// A folder that was never added must not hide what was moved through it.
	unknown := c.folder(u, two)
	c.move(u, inside, two)
	c.complete(u, share)
	c.exec(`DELETE FROM share_items WHERE node_id = ?`, unknown)
	c.move(u, file.node, unknown)
	c.move(u, unknown, private)
	c.wantReceived(bob, share, "after moving out a folder without a key", one, two, single.node, inside)

	ordinary := shareBody(testFile{node: two}, bob.id, nil)
	ordinary["items"] = shareItems(two, inside)
	c.want(200, u, "POST", "/shares", ordinary)
	c.move(u, inside, private)
	c.wantReceived(bob, ordinary["id"].(string), "a share without updates is as before", two, inside)

	body := shareBody(single, bob.id, nil)
	body["owner_envelope"], body["vault_version"] = symmetric(32), 1
	c.want(400, u, "POST", "/shares", body)
	body["items"], body["vault_version"] = shareItems(one), 2
	c.want(409, u, "POST", "/shares", body)
	body["vault_version"], body["owner_envelope"] = 1, hpke()
	c.want(400, u, "POST", "/shares", body)
}

func TestMovesByOtherProgramsLeaveUpdatingShares(t *testing.T) {
	c := newCloud(t)
	u, bob := c.user("anna"), c.user("bob")
	folder := c.folder(u, nil)
	file, other := c.file(u, folder), c.file(u, folder)
	share := c.updatingShare(u, bob.id, folder, file.node, other.node)
	token := u.with(identity.AllScopes...)
	c.move(token, file.node, nil)
	c.want(200, token, "POST", "/nodes/"+other.node+"/trash", nil)
	c.wantReceived(bob, share, "after changes with an API token", folder)
	for path, method := range map[string]string{"/shares/incomplete": "GET", "/shares/" + share + "/items": "POST", "/shares/" + share + "/updates": "DELETE"} {
		if r := c.call(token, method, path, obj{"items": shareItems(file.node)}); r.status != 404 && r.status != 405 {
			t.Errorf("%s %s = %d with a token", method, path, r.status)
		}
	}
}

func TestUpdatingShareLimits(t *testing.T) {
	c := newCloud(t)
	u, bob := c.user("anna"), c.user("bob")
	folder := c.folder(u, nil)
	share := c.updatingShare(u, bob.id, folder)
	c.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO nodes (id, user_id, parent_id, kind, key_envelope, meta_envelope, created_at, updated_at)
		SELECT lower(hex(randomblob(16))), ?, ?, 'folder', zeroblob(62), x'01', 0, 0 FROM n`, sharing.MaxItems+9, u.id, folder)
	ids, total := c.missing(u, share)
	if len(ids) != sharing.MaxItems-1 || total != sharing.MaxItems+9 {
		t.Fatalf("%d of %d are offered", len(ids), total)
	}

	c.exec(`UPDATE users SET quota_bytes = used_bytes + 10 * 190 WHERE id = ?`, u.id)
	add := func() any {
		return c.want(200, u, "POST", "/shares/"+share+"/items", obj{"items": shareItems(ids[:30]...)})["added"]
	}
	if added := add(); added != 10.0 {
		t.Fatalf("%v items fit into the storage", added)
	}
	if r := c.call(u, "POST", "/shares/"+share+"/items", obj{"items": shareItems(ids[10:20]...)}); r.code() != "quota_exceeded" {
		t.Fatalf("full storage = %d %s", r.status, r.body)
	}
	c.exec(`UPDATE users SET quota_bytes = 0`)
	c.want(200, u, "POST", "/shares/"+share+"/items", obj{"items": shareItems(ids...)})
	if n := c.count(`SELECT count(*) FROM share_items`); n != sharing.MaxItems {
		t.Fatalf("%d items", n)
	}
	if ids, total := c.missing(u, share); len(ids) != 0 || total != 10 {
		t.Fatalf("a full share offers %d of %d", len(ids), total)
	}
	extra := c.file(u, folder)
	if added := c.want(200, u, "POST", "/shares/"+share+"/items", obj{"items": shareItems(extra.node)})["added"]; added != 0.0 {
		t.Fatal("the limit of items is not kept")
	}
	c.exec(`UPDATE shares SET expires_at = 1`)
	c.want(404, u, "POST", "/shares/"+share+"/items", obj{"items": shareItems(extra.node)})
	if list := c.want(200, u, "GET", "/shares/incomplete", nil)["shares"].([]any); len(list) != 0 {
		t.Fatal("an expired share is offered")
	}
}

func TestRotationOfShareKeys(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	folder, plain, updating := testID(), testID(), testID()
	s.exec(`INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at) VALUES (?, ?, 'folder', x'01', x'01', 0, 0)`, folder, p.id)
	for _, id := range []string{plain, updating} {
		body := obj{"id": id, "type": "link", "envelope": symmetric(32), "items": shareItems(folder)}
		if id == updating {
			body["owner_envelope"], body["vault_version"] = symmetric(32), 1
		}
		p.want(200, "POST", "/shares", body)
	}
	keys := p.want(200, "GET", "/vault/keys", nil)
	if list := keys["shares"].([]any); len(list) != 1 || list[0].(obj)["id"] != updating {
		t.Fatalf("keys = %v", keys)
	}
	sealed := obj{"id": updating, "key_envelope": symmetric(32)}
	rotation := func(shares ...obj) obj {
		r := p.rotation(1, folder)
		if shares != nil {
			r["shares"] = shares
		}
		return r
	}
	for name, body := range map[string]obj{
		"missing": rotation(), "unknown": rotation(obj{"id": testID(), "key_envelope": symmetric(32)}),
		"without updates": rotation(obj{"id": plain, "key_envelope": symmetric(32)}), "surplus": rotation(sealed, sealed),
	} {
		if code, text := p.send(p.request("POST", "/vault/rotate", body)); code != 409 {
			t.Errorf("%s = %d %s", name, code, text)
		}
	}
	p.want(204, "POST", "/vault/rotate", rotation(sealed))
	keys = p.want(200, "GET", "/vault/keys", nil)
	if list := keys["shares"].([]any); list[0].(obj)["key_envelope"] != sealed["key_envelope"] {
		t.Fatal("the key of the share was not replaced")
	}
	if n := s.number(`SELECT count(*) FROM shares WHERE owner_envelope IS NOT NULL`); n != 1 {
		t.Fatal(fmt.Sprint("shares with an owner key: ", n))
	}
}
