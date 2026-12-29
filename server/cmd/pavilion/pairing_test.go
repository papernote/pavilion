package main

import (
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/instance"
)

const contentA, contentB, contentC = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "cccccccccccccccccccccccccccccccc"

func (i testServer) exec(t *testing.T, queries ...string) {
	t.Helper()
	db, err := database.Open(t.Context(), i.path("db/pavilion.db"), i.path("backups"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Write(t.Context(), func(tx *sql.Tx) error {
		for _, q := range queries {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func addContent(id string) []string {
	return []string{
		`INSERT OR IGNORE INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope, vault_recovery_envelope,
			account_public_key, account_private_envelope, created_at) VALUES ('u', 'anna', 'admin', '{}', '', x'', x'', x'', x'', x'', 0)`,
		`INSERT INTO contents VALUES ('` + id + `', 'u', 29, 65536, 1, 0)`,
		`INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, content_id, content_key_envelope, manifest_envelope, created_at, updated_at)
			VALUES ('n` + id + `', 'u', 'file', x'', x'', '` + id + `', x'', x'', 0, 0)`,
	}
}

// object stores a content that is older than a day.
func (i testServer) object(t *testing.T, id string) string {
	t.Helper()
	dir := i.path(filepath.Join("objects", id[:2], id[2:4], id))
	old := time.Now().Add(-25 * time.Hour)
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "0"), make([]byte, 29), 0o600), os.Chtimes(dir, old, old)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func newTestServerWithFile(t *testing.T) testServer {
	t.Helper()
	i := newInstance(t)
	if _, err := i.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	i.start(t)()
	i.exec(t, addContent(contentA)...)
	i.object(t, contentA)
	return i
}

func (i testServer) refuses(t *testing.T, reason string) {
	t.Helper()
	if _, err := i.run(t, "serve"); err == nil || !strings.Contains(err.Error(), reason) || !strings.Contains(err.Error(), "pavilion-server pair") {
		t.Fatalf("got %v, want %q", err, reason)
	}
}

func (i testServer) removeDatabase(t *testing.T) {
	t.Helper()
	if err := os.RemoveAll(i.path("db")); err != nil {
		t.Fatal(err)
	}
}

func TestMissingDatabaseIsRefused(t *testing.T) {
	i := newTestServerWithFile(t)
	object := i.object(t, contentA)
	i.start(t)()
	i.removeDatabase(t)
	i.refuses(t, "there is no database")
	if exists(i.path("db/pavilion.db")) {
		t.Fatal("a refused start created a database")
	}
	if err := os.WriteFile(i.path("db/pavilion.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	i.refuses(t, "there is no database")
	if err := os.Remove(i.path("objects/.pavilion-instance")); err != nil {
		t.Fatal(err)
	}
	i.refuses(t, "there is no database")

	if out, err := i.run(t, "pair"); err != nil || !strings.HasPrefix(out, "paired as instance ") {
		t.Fatalf("%q %v", out, err)
	}
	i.start(t)()
	if !exists(object) {
		t.Fatal("pairing deleted an unknown object")
	}
}

func TestWrongDatabaseOrStorageIsRefused(t *testing.T) {
	i, other := newTestServerWithFile(t), newTestServerWithFile(t)
	i.start(t)()
	marker := i.path("objects/.pavilion-instance")
	own, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	foreign, _ := os.ReadFile(other.path("objects/.pavilion-instance"))
	if err := os.WriteFile(marker, foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	i.refuses(t, "belongs to instance")

	// Without a marker, only matching contents show that both belong together.
	os.Remove(marker)
	i.start(t)()
	if again, _ := os.ReadFile(marker); string(again) != string(own) {
		t.Fatalf("marker = %q, want %q", again, own)
	}
	os.Remove(marker)
	if err := os.Rename(i.path("objects/aa"), i.path("away")); err != nil {
		t.Fatal(err)
	}
	i.refuses(t, "none of the files")
	i.object(t, contentB)
	i.refuses(t, "none of the files")
	i.exec(t, `DELETE FROM nodes`, `DELETE FROM contents`)
	i.refuses(t, "the database has no files")
}

func TestRestoreKeepsPairing(t *testing.T) {
	i := newTestServerWithFile(t)
	backup, err := i.run(t, "backup")
	if err != nil {
		t.Fatal(err)
	}
	// Afterwards the file gets new content, which deletes the old one, and another file is uploaded.
	i.exec(t, append(addContent(contentC), `INSERT INTO contents VALUES ('`+contentB+`', 'u', 29, 65536, 1, 0)`,
		`UPDATE nodes SET content_id = '`+contentB+`' WHERE id = 'n`+contentA+`'`, `DELETE FROM contents WHERE id = '`+contentA+`'`)...)
	os.RemoveAll(i.object(t, contentA))
	b, c := i.object(t, contentB), i.object(t, contentC)

	if _, err := i.run(t, "restore", backup); err != nil {
		t.Fatal(err)
	}
	i.start(t)()
	if !exists(b) || !exists(c) {
		t.Fatal("a restored database deleted newer objects")
	}
	out, err := i.run(t, "check")
	for _, want := range []string{"missing " + contentA + " (user anna)", "unreferenced " + contentB, "unreferenced " + contentC,
		"1 contents, 1 missing, 0 damaged, 0 users miscounted", "2 objects, 2 unreferenced"} {
		if err == nil || !strings.Contains(out, want) {
			t.Fatalf("check lacks %q: %v\n%s", want, err, out)
		}
	}

	// A new machine gets the same objects and the same backup.
	next := newInstance(t)
	if _, err := next.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(next.path("objects"), os.DirFS(i.path("objects"))); err != nil {
		t.Fatal(err)
	}
	if _, err := next.run(t, "restore", backup); err != nil {
		t.Fatal(err)
	}
	next.start(t)()
}

func TestCheckReportsDamage(t *testing.T) {
	i := newTestServerWithFile(t)
	stop := i.start(t)
	if out, err := i.run(t, "check"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	stop()
	if err := os.Truncate(filepath.Join(i.object(t, contentA), "0"), 5); err != nil {
		t.Fatal(err)
	}
	i.exec(t, `UPDATE users SET used_bytes = used_bytes + 7`)
	out, err := i.run(t, "check")
	if err == nil || !strings.Contains(out, "damaged "+contentA) || !strings.Contains(out, "miscounted user anna: used_bytes") {
		t.Fatalf("%v\n%s", err, out)
	}
	empty := newInstance(t)
	if _, err := empty.run(t, "check"); !errors.Is(err, database.ErrMissing) || exists(empty.path("db")) || exists(empty.path("objects")) {
		t.Fatalf("check of nothing: %v", err)
	}
}

func TestFirstStartWithEmptyDirectories(t *testing.T) {
	i := newInstance(t)
	if _, err := i.run(t, "cert"); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"db", "objects", "objects/lost+found", "uploads", "backups", "logs"} {
		if err := os.Mkdir(i.path(dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	i.start(t)()
	i.start(t)()
}

func TestSecondServerIsRefused(t *testing.T) {
	i := newTestServerWithFile(t)
	backup, err := i.run(t, "backup")
	if err != nil {
		t.Fatal(err)
	}
	stop := i.start(t)
	twin := newInstance(t)
	env := append([]string{}, i.env...)
	for _, e := range twin.env {
		if strings.HasPrefix(e, "PAVILION_LISTEN=") || strings.HasPrefix(e, "PAVILION_HTTP_REDIRECT") || strings.HasPrefix(e, "PAVILION_DATABASE") {
			env = append(env, e)
		}
	}
	for name, args := range map[string][]string{"serve": {"serve"}, "pair": {"pair"}, "restore": {"restore", backup}} {
		if _, err := i.run(t, args...); !errors.Is(err, instance.ErrLocked) {
			t.Errorf("%s: %v", name, err)
		}
	}
	twin.env = env
	if _, err := twin.run(t, "serve"); !errors.Is(err, instance.ErrLocked) {
		t.Errorf("another database with the same storage: %v", err)
	}
	if _, err := i.run(t, "backup"); err != nil {
		t.Errorf("backup beside a running server: %v", err)
	}
	stop()
	i.start(t)
}

func TestStartRemovesTemporaryFiles(t *testing.T) {
	i := newTestServerWithFile(t)
	left := i.path("uploads/.tmp/chunk-crashed")
	if err := os.WriteFile(left, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	i.start(t)
	if exists(left) {
		t.Fatal("a temporary file survived the start")
	}
}

func (i testServer) replaceDatabase(t *testing.T, data []byte) {
	t.Helper()
	os.Remove(i.path("db/pavilion.db-wal"))
	os.Remove(i.path("db/pavilion.db-shm"))
	if err := os.WriteFile(i.path("db/pavilion.db"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRolledBackDatabaseKeepsNewerObjects(t *testing.T) {
	i := newTestServerWithFile(t)
	old, err := os.ReadFile(i.path("db/pavilion.db"))
	if err != nil {
		t.Fatal(err)
	}
	i.exec(t, addContent(contentB)...)
	b := i.object(t, contentB)
	i.replaceDatabase(t, old)
	i.start(t)()
	if err := os.Remove(i.path("objects/.pavilion-instance")); err != nil {
		t.Fatal(err)
	}
	i.start(t)()
	if !exists(b) {
		t.Fatal("a start with an older database deleted a newer object")
	}
}

// The backup is made while B is uploaded; B is committed afterwards.
func TestRestoredUploadKeepsCommittedObject(t *testing.T) {
	i := newTestServerWithFile(t)
	i.exec(t, `INSERT INTO uploads VALUES ('`+contentB+`', 'u', 'n', NULL, 65536, 1, 29, 0, 1)`)
	backup, err := i.run(t, "backup")
	if err != nil {
		t.Fatal(err)
	}
	i.exec(t, append([]string{`DELETE FROM uploads`}, addContent(contentB)...)...)
	b := i.object(t, contentB)
	out, err := i.run(t, "restore", backup)
	if err != nil {
		t.Fatal(err)
	}
	stop := i.start(t)
	for deadline := time.Now().Add(10 * time.Second); i.rows(t, "uploads") != 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the upload did not expire")
		}
	}
	stop()
	if !exists(b) {
		t.Fatal("upload expiry deleted a committed object")
	}
	kept := strings.TrimPrefix(strings.Split(out, "\n")[0], "previous database kept at ")
	if _, err := i.run(t, "restore", kept); err != nil {
		t.Fatal(err)
	}
	if out, err := i.run(t, "check"); err != nil {
		t.Fatalf("after undoing the restore: %v\n%s", err, out)
	}
}

func (i testServer) rows(t *testing.T, table string) (n int) {
	t.Helper()
	db, err := database.Inspect(t.Context(), i.path("db/pavilion.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeleteUnreferencedDoubtsTheDatabase(t *testing.T) {
	remove := []string{"check", "--delete-unreferenced", "--yes"}
	for name, doubt := range map[string]func(*testing.T, testServer){
		"no users": func(t *testing.T, i testServer) {
			i.removeDatabase(t)
			if _, err := i.run(t, "pair"); err != nil {
				t.Fatal(err)
			}
		},
		"no contents": func(t *testing.T, i testServer) { i.exec(t, `DELETE FROM nodes`, `DELETE FROM contents`) },
		"missing": func(t *testing.T, i testServer) {
			i.exec(t, addContent(contentC)...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			i := newTestServerWithFile(t)
			b := i.object(t, contentB)
			doubt(t, i)
			if out, err := i.run(t, remove...); err == nil || !strings.Contains(err.Error(), "nothing was deleted") || !exists(b) {
				t.Fatalf("%v\n%s", err, out)
			}
			if out, _ := i.run(t, append(remove, "--accept-doubtful-database")...); exists(b) {
				t.Fatalf("the explicit flag has no effect\n%s", out)
			}
		})
	}
}

func TestDeleteUnreferenced(t *testing.T) {
	i := newTestServerWithFile(t)
	a, b, c := i.object(t, contentA), i.object(t, contentB), i.object(t, contentC)
	now := time.Now()
	if err := os.Chtimes(c, now, now); err != nil {
		t.Fatal(err)
	}
	ask := func(answer string, args ...string) (string, error) {
		var out buffer
		err := command{i.env, strings.NewReader(answer), &out, io.Discard}.run(t.Context(), append([]string{"check", "--delete-unreferenced"}, args...))
		return out.String(), err
	}
	stop := i.start(t)
	if _, err := ask("delete 1\n"); !errors.Is(err, instance.ErrLocked) {
		t.Fatalf("beside a running server: %v", err)
	}
	stop()
	for _, answer := range []string{"", "yes\n", "delete 2\n"} {
		out, err := ask(answer)
		if err == nil || !strings.Contains(out, "to delete: 1 unreferenced objects, 29 bytes; 1 younger") || !strings.Contains(out, "WARNING") {
			t.Fatalf("answer %q: %v\n%s", answer, err, out)
		}
	}
	if !exists(b) {
		t.Fatal("deleted without confirmation")
	}
	if out, err := ask("delete 1\n"); err != nil || !strings.Contains(out, "deleted 1 objects") {
		t.Fatalf("%v\n%s", err, out)
	}
	if exists(b) || !exists(a) || !exists(c) {
		t.Fatal("wrong objects deleted")
	}
	old := now.Add(-25 * time.Hour)
	if err := os.Chtimes(c, old, old); err != nil {
		t.Fatal(err)
	}
	marker := i.path("objects/.pavilion-instance")
	own, _ := os.ReadFile(marker)
	os.WriteFile(marker, []byte(contentA), 0o600)
	if _, err := ask("", "--yes"); err == nil || !exists(c) {
		t.Fatalf("deleted with an unpaired database: %v", err)
	}
	os.WriteFile(marker, own, 0o600)
	if _, err := ask("", "--yes"); err != nil || exists(c) {
		t.Fatalf("--yes: %v", err)
	}
}
