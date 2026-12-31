package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"pavilion/server/migrations"
)

type paths struct{ db, backups string }

func newPaths(t *testing.T) paths {
	// The odd name checks that the DSN is escaped.
	dir := filepath.Join(t.TempDir(), "a b?#%41")
	return paths{filepath.Join(dir, "db", "pavilion.db"), filepath.Join(dir, "backups")}
}

func mustOpen(t *testing.T, p paths) *DB {
	t.Helper()
	db, err := Open(t.Context(), p.db, p.backups)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func set(t *testing.T, db *DB, key, value string) {
	t.Helper()
	err := db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, db *DB, key string) string {
	t.Helper()
	var v string
	err := db.Read().QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return v
}

func TestPragmasAndPermissions(t *testing.T) {
	p := newPaths(t)
	db := mustOpen(t, p)
	for name, conn := range map[string]*sql.DB{"read": db.Read(), "write": db.write} {
		var mode string
		var fk, busy int
		if err := errors.Join(
			conn.QueryRow("PRAGMA journal_mode").Scan(&mode),
			conn.QueryRow("PRAGMA foreign_keys").Scan(&fk),
			conn.QueryRow("PRAGMA busy_timeout").Scan(&busy),
		); err != nil {
			t.Fatal(err)
		}
		if mode != "wal" || fk != 1 || busy != 10000 {
			t.Fatalf("%s: mode=%s fk=%d busy=%d", name, mode, fk, busy)
		}
	}
	if _, err := db.Read().Exec("DELETE FROM settings"); err == nil {
		t.Fatal("read pool accepted a write")
	}
	info, err := os.Stat(p.db)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, err = %v", info.Mode(), err)
	}
}

func TestPersistsAcrossRestart(t *testing.T) {
	p := newPaths(t)
	db := mustOpen(t, p)
	set(t, db, "k", "v")
	db.Close()
	db = mustOpen(t, p)
	if get(t, db, "k") != "v" {
		t.Fatal("value lost")
	}
	if list, _ := ListBackups(p.backups); len(list) != 0 {
		t.Fatalf("restart without migration made backups: %v", list)
	}
}

func TestWriteRollsBack(t *testing.T) {
	db := mustOpen(t, newPaths(t))
	boom := errors.New("boom")
	err := db.Write(t.Context(), func(tx *sql.Tx) error {
		tx.Exec("INSERT INTO settings VALUES ('k', 'v')")
		return boom
	})
	if !errors.Is(err, boom) || get(t, db, "k") != "" {
		t.Fatalf("err = %v", err)
	}
}

func TestConcurrentWritersAndReaders(t *testing.T) {
	db := mustOpen(t, newPaths(t))
	set(t, db, "n", "0")
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			err := db.Write(context.Background(), func(tx *sql.Tx) error {
				var n int
				if err := tx.QueryRow("SELECT value FROM settings WHERE key = 'n'").Scan(&n); err != nil {
					return err
				}
				_, err := tx.Exec("UPDATE settings SET value = CAST(? AS TEXT) WHERE key = 'n'", n+1)
				return err
			})
			if err != nil {
				t.Error(err)
			}
			if err := db.Ping(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := get(t, db, "n"); got != "20" {
		t.Fatalf("n = %s", got)
	}
}

func released(t *testing.T, count int) fstest.MapFS {
	t.Helper()
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if count > 0 {
		names = names[:count]
	}
	m := fstest.MapFS{}
	for _, name := range names {
		body, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		m[name] = &fstest.MapFile{Data: body}
	}
	return m
}

func withMigrations(t *testing.T, extra ...string) fstest.MapFS {
	t.Helper()
	m := released(t, 0)
	for _, body := range extra {
		m[fmt.Sprintf("%04d_next.sql", len(m)+1)] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

func TestShareItemsMigrationKeepsFiles(t *testing.T) {
	p := newPaths(t)
	db, err := open(t.Context(), p.db, p.backups, released(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	usage := func(db *DB) (used, nodes, shares int64) {
		t.Helper()
		if err := db.Read().QueryRow(`SELECT used_bytes, (SELECT count(*) FROM nodes), (SELECT count(*) FROM shares) FROM users`).
			Scan(&used, &nodes, &shares); err != nil {
			t.Fatal(err)
		}
		return used, nodes, shares
	}
	exec := func(query string) {
		t.Helper()
		if err := db.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec(query)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope, vault_recovery_envelope,
		account_public_key, account_private_envelope, created_at) VALUES ('u', 'anna', 'user', '', '', x'', x'', x'', x'', x'', 0)`)
	exec(`INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at) VALUES ('n', 'u', 'folder', x'00', x'00', 0, 0)`)
	before, _, _ := usage(db)
	exec(`INSERT INTO shares (id, owner_id, node_id, type, envelope, created_at) VALUES ('s', 'u', 'n', 'link', x'0000', 0)`)
	db.Close()

	used, nodes, shares := usage(mustOpen(t, p))
	if used != before || nodes != 1 || shares != 0 {
		t.Fatalf("used %d of %d, %d nodes, %d shares", used, before, nodes, shares)
	}
}

func TestTwoFactorMigrationKeepsApprovedDevices(t *testing.T) {
	p := newPaths(t)
	db, err := open(t.Context(), p.db, p.backups, released(t, 2))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope, vault_recovery_envelope,
				account_public_key, account_private_envelope, created_at) VALUES ('u', 'anna', 'user', '', '', x'', x'', x'', x'', x'', 0);
			INSERT INTO devices (id, user_id, name, kind, status, public_key, secret_hash, envelope, created_at, last_seen_at, last_ip) VALUES
				('old', 'u', 'Laptop', 'web', 'approved', x'01', x'02', x'03', 4, 5, '192.0.2.1'), ('new', 'u', 'Phone', 'web', 'pending', x'01', x'02', NULL, 4, 5, '');
			INSERT INTO sessions (id, token_hash, csrf_token, user_id, device_id, created_at, last_seen_at, expires_at, ip, user_agent)
				SELECT id, CAST(id AS BLOB), '', 'u', id, 0, 0, 0, '', '' FROM devices;
			INSERT INTO api_tokens (id, user_id, device_id, name, secret_hash, created_at) SELECT id, 'u', id, '', x'', 0 FROM devices`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	db.Close()

	db = mustOpen(t, p)
	var got string
	if err := db.Read().QueryRow(`SELECT group_concat(id || name || kind || hex(public_key) || hex(secret_hash) || hex(envelope) || created_at || last_seen_at || last_ip)
		FROM devices`).Scan(&got); err != nil || got != "oldLaptopweb01020345192.0.2.1" {
		t.Errorf("devices = %q, %v", got, err)
	}
	for _, table := range []string{"sessions", "api_tokens"} {
		if err := db.Read().QueryRow(`SELECT group_concat(id || ':' || coalesce(device_id, '') ORDER BY id) FROM ` + table).Scan(&got); err != nil || got != "new:,old:old" {
			t.Errorf("%s = %q, %v", table, got, err)
		}
	}
	// The rebuilt table must still end what depends on it.
	if err := db.Write(t.Context(), func(tx *sql.Tx) error { _, err := tx.Exec(`DELETE FROM devices`); return err }); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.Read().QueryRow(`SELECT (SELECT count(*) FROM sessions) + (SELECT count(*) FROM api_tokens)`).Scan(&left); err != nil || left != 2 {
		t.Errorf("%d rows left, %v", left, err)
	}
}

func TestTrashMigrationStartsTheTimeAgain(t *testing.T) {
	p := newPaths(t)
	db, err := open(t.Context(), p.db, p.backups, released(t, 6))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope, vault_recovery_envelope,
				account_public_key, account_private_envelope, created_at) VALUES ('u', 'anna', 'user', '', '', x'', x'', x'', x'', x'', 0);
			INSERT INTO nodes (id, user_id, kind, key_envelope, meta_envelope, created_at, updated_at, trashed_at) VALUES
				('live', 'u', 'folder', x'00', x'00', 0, 0, NULL), ('old', 'u', 'folder', x'00', x'00', 0, 0, 1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	db.Close()

	before := time.Now().UnixMilli()
	db = mustOpen(t, p)
	var days, trashed, live int64
	if err := db.Read().QueryRow(`SELECT (SELECT trash_days FROM users), (SELECT trashed_at FROM nodes WHERE id = 'old'),
		(SELECT count(*) FROM nodes WHERE id = 'live' AND trashed_at IS NULL)`).Scan(&days, &trashed, &live); err != nil {
		t.Fatal(err)
	}
	if days != 30 || trashed < before-1000 || trashed > time.Now().UnixMilli()+1000 || live != 1 {
		t.Fatalf("%d days, trashed at %d instead of about %d, %d live", days, trashed, before, live)
	}
	// Without the index every hourly run would read all files.
	var plan string
	rows, err := db.Read().Query(`EXPLAIN QUERY PLAN SELECT id FROM users u WHERE EXISTS (SELECT 1 FROM nodes n WHERE n.user_id = u.id AND n.trashed_at <= ?1 - u.trash_days * ?2)`, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if !strings.Contains(plan, "nodes_trashed") {
		t.Fatalf("plan = %s", plan)
	}
}

func TestMigrationBacksUpFirst(t *testing.T) {
	p := newPaths(t)
	db := mustOpen(t, p)
	set(t, db, "k", "v")
	db.Close()

	db, err := open(t.Context(), p.db, p.backups, withMigrations(t, "CREATE TABLE extra (id TEXT) STRICT;", "DELETE FROM settings;"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.SchemaVersion() != len(released(t, 0))+2 || get(t, db, "k") != "" {
		t.Fatal("migrations not applied")
	}
	list, err := ListBackups(p.backups)
	if err != nil || len(list) != 1 || list[0].Kind != KindPreMigration {
		t.Fatalf("backups = %v, err = %v", list, err)
	}
	old := mustOpen(t, paths{filepath.Join(p.backups, list[0].Name), p.backups})
	if old.SchemaVersion() != len(released(t, 0)) || get(t, old, "k") != "v" {
		t.Fatal("backup does not hold the previous state")
	}
}

func TestFailedMigrationLeavesDatabaseIntact(t *testing.T) {
	for name, body := range map[string]string{
		"syntax":      "CREATE TABLE extra (id TEXT) STRICT; NONSENSE;",
		"foreign key": "INSERT INTO invites VALUES ('i', x'00', 'nobody', 0, NULL, NULL);",
	} {
		t.Run(name, func(t *testing.T) {
			p := newPaths(t)
			db := mustOpen(t, p)
			set(t, db, "k", "v")
			db.Close()
			if _, err := open(t.Context(), p.db, p.backups, withMigrations(t, body)); err == nil {
				t.Fatal("expected failure")
			}
			if get(t, mustOpen(t, p), "k") != "v" {
				t.Fatal("data lost")
			}
		})
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	p := newPaths(t)
	db, err := open(t.Context(), p.db, p.backups, withMigrations(t, "CREATE TABLE extra (id TEXT) STRICT;"))
	if err != nil {
		t.Fatal(err)
	}
	backup, err := db.Backup(t.Context(), p.backups, KindManual)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := Open(t.Context(), p.db, p.backups); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("open err = %v", err)
	}
	if _, err := Restore(t.Context(), p.db, filepath.Join(p.backups, backup.Name)); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("restore err = %v", err)
	}
}

func TestRefusesForeignDatabase(t *testing.T) {
	p := newPaths(t)
	os.MkdirAll(filepath.Dir(p.db), 0o700)
	conn, err := connect(p.db, plainPragmas)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("CREATE TABLE other (x)"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if _, err := Open(t.Context(), p.db, p.backups); err == nil || !strings.Contains(err.Error(), "not a Pavilion database") {
		t.Fatalf("err = %v", err)
	}
}

func TestMigrationSequence(t *testing.T) {
	for _, m := range []fstest.MapFS{{}, {"0002_x.sql": {}}, {"first.sql": {}}} {
		if _, err := loadMigrations(m); err == nil {
			t.Fatalf("accepted %v", m)
		}
	}
}

func TestBackupAndRestore(t *testing.T) {
	p := newPaths(t)
	db := mustOpen(t, p)
	set(t, db, "k", "old")
	backup, err := db.Backup(t.Context(), p.backups, KindManual)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(p.backups, backup.Name)
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 || info.Size() != backup.Size || backup.Size == 0 {
		t.Fatalf("backup file %v", info)
	}
	set(t, db, "k", "new")

	if _, err := Restore(t.Context(), p.db, file); !errors.Is(err, ErrInUse) {
		t.Fatalf("restore over a live database: %v", err)
	}
	if get(t, db, "k") != "new" {
		t.Fatal("refused restore changed data")
	}
	db.Close()

	kept, err := Restore(t.Context(), p.db, file)
	if err != nil {
		t.Fatal(err)
	}
	db = mustOpen(t, p)
	if get(t, db, "k") != "old" {
		t.Fatal("not restored")
	}
	if previous := mustOpen(t, paths{kept, p.backups}); get(t, previous, "k") != "new" {
		t.Fatal("previous database was not kept")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p.db), "*restoring*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestRestoreOverDamagedDatabase(t *testing.T) {
	p := newPaths(t)
	db := mustOpen(t, p)
	set(t, db, "k", "v")
	backup, err := db.Backup(t.Context(), p.backups, KindManual)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	garbage := strings.Repeat("garbage!", 1024)
	os.WriteFile(p.db, []byte(garbage), 0o600)
	os.WriteFile(p.db+"-wal", []byte("stale"), 0o600)

	kept, err := Restore(t.Context(), p.db, filepath.Join(p.backups, backup.Name))
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(kept); string(data) != garbage {
		t.Fatal("damaged database was not kept")
	}
	if get(t, mustOpen(t, p), "k") != "v" {
		t.Fatal("not restored")
	}
}

func TestRestoreRejectsBadBackup(t *testing.T) {
	p := newPaths(t)
	db := mustOpen(t, p)
	set(t, db, "k", "v")
	db.Close()
	bad := filepath.Join(t.TempDir(), "bad.db")
	for _, body := range []string{"", strings.Repeat("not a database", 100)} {
		os.WriteFile(bad, []byte(body), 0o600)
		if _, err := Restore(t.Context(), p.db, bad); err == nil {
			t.Fatal("accepted a bad backup")
		}
	}
	if get(t, mustOpen(t, p), "k") != "v" {
		t.Fatal("data lost")
	}
}

func TestPruneOnlyCountsOwnBackups(t *testing.T) {
	p := newPaths(t)
	copyTo := func(source Backup, stamp string) string {
		t.Helper()
		name := "pavilion-" + stamp + "-scheduled.db"
		data, err := os.ReadFile(filepath.Join(p.backups, source.Name))
		if err == nil {
			err = os.WriteFile(filepath.Join(p.backups, name), data, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		return name
	}
	backup := func(db *DB, kind Kind) Backup {
		t.Helper()
		b, err := db.Backup(t.Context(), p.backups, kind)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	names := func() (out []string) {
		all, err := ListBackups(p.backups)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range all {
			out = append(out, b.Name)
		}
		return out
	}
	foreign := mustOpen(t, paths{filepath.Join(t.TempDir(), "foreign.db"), p.backups})
	addUser(t, foreign)
	other := backup(foreign, KindManual)
	db := mustOpen(t, p)
	manual := backup(db, KindManual)
	kept := []string{other.Name, manual.Name, copyTo(manual, "20990101T000000.000Z"), copyTo(other, "20990102T000000.000Z"), copyTo(other, "20200101T000000.000Z"),
		"pavilion-20200102T000000.000Z-scheduled.db", "pavilion-20990103T000000.000Z-scheduled.db"}
	for _, name := range kept[5:] {
		if err := os.WriteFile(filepath.Join(p.backups, name), []byte("damaged"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, found, err := db.LastBackup(t.Context(), p.backups, KindScheduled); err != nil || found {
		t.Fatalf("a foreign or future backup counts as ours: %v, %v", found, err)
	}
	old := []string{copyTo(manual, "20200103T000000.000Z"), copyTo(manual, "20200104T000000.000Z")}
	last := backup(db, KindScheduled)
	if got, found, err := db.LastBackup(t.Context(), p.backups, KindScheduled); err != nil || !found || got.Name != last.Name {
		t.Fatalf("last = %v, %v, %v", got, found, err)
	}

	prune := func(keep int, want ...string) {
		t.Helper()
		if err := db.PruneBackups(t.Context(), p.backups, KindScheduled, keep); err != nil {
			t.Fatal(err)
		}
		want = append(want, kept...)
		got := names()
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("keep %d left %v, want %v", keep, got, want)
		}
	}
	prune(1, old[0], old[1], last.Name)
	addUser(t, db)
	prune(0, old[0], old[1], last.Name)
	prune(2, old[1], last.Name)
	prune(1, last.Name)
}

func addUser(t *testing.T, db *DB) {
	t.Helper()
	if err := db.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO users (id, username, role, kdf, auth_hash, recovery_hash, vault_password_envelope,
			vault_recovery_envelope, account_public_key, account_private_envelope, created_at)
			VALUES ('u', 'u', 'user', '', '', x'', x'', x'', x'', x'', 0)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStaleBackupTempFiles(t *testing.T) {
	p := newPaths(t)
	db := mustOpen(t, p)
	os.MkdirAll(p.backups, 0o700)
	old, young, foreign := filepath.Join(p.backups, ".tmp-1"), filepath.Join(p.backups, ".tmp-2"), filepath.Join(p.backups, "notes")
	past := time.Now().Add(-25 * time.Hour)
	for _, name := range []string{old, young, foreign} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Chtimes(old, past, past), os.Chtimes(foreign, past, past)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Backup(t.Context(), p.backups, KindManual); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{old: false, young: true, foreign: true} {
		if _, err := os.Stat(name); (err == nil) != want {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestInspectChangesNothing(t *testing.T) {
	p := newPaths(t)
	if _, err := Inspect(t.Context(), p.db); !errors.Is(err, ErrMissing) {
		t.Fatalf("missing file: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(p.db)); !os.IsNotExist(err) {
		t.Fatal("Inspect created something")
	}
	db := mustOpen(t, p)
	conn, err := Inspect(t.Context(), p.db)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	id, err := InstanceID(t.Context(), conn)
	if err != nil || len(id) != 32 || id != get(t, db, InstanceKey) {
		t.Fatalf("id = %q, %v", id, err)
	}
	if _, err := conn.Exec("DELETE FROM settings"); err == nil {
		t.Fatal("Inspect allows writes")
	}
}
