package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestFullFilesystemIsExplained(t *testing.T) {
	f := newFixture(t)
	f.router.Internal.Handle("GET", "/full", domain(func(http.ResponseWriter, *http.Request) error {
		return fmt.Errorf("store chunk: %w", os.WriteFile("/dev/full", []byte("x"), 0o600))
	}))
	if w := f.do("GET", "/api/v1/full", ""); w.Code != http.StatusInsufficientStorage || !strings.Contains(w.Body.String(), "server_full") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestFullDatabaseIsExplained(t *testing.T) {
	c := newCloud(t)
	u := c.user("anna")
	limit := func(pages int) {
		if err := c.db.Write(t.Context(), func(tx *sql.Tx) error {
			var n int
			return tx.QueryRow(fmt.Sprintf("PRAGMA max_page_count = %d", pages)).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
	}
	limit(1)
	r := cloudReply{status: http.StatusOK}
	for range 1000 {
		if r = c.call(u, "POST", "/nodes", folderBody(testID(), nil)); r.status != http.StatusOK {
			break
		}
	}
	if r.status != http.StatusInsufficientStorage || r.code() != "server_full" {
		t.Fatalf("%d %s", r.status, r.body)
	}
	limit(1 << 30)
	c.folder(u, nil)
}
