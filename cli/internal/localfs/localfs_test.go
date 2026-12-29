package localfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"pavilion/cli/internal/crypto"
)

func TestCheckName(t *testing.T) {
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "a\x00", "a\n", "a\u0085", "\xff", "CON", "con.txt", "Nul", "aux.tar.gz", "COM1", "lpt9.x", "COM¹", "CONIN$", "prn .txt", "con:x"} {
		if err := checkName(name, false); !errors.Is(err, crypto.ErrUnsafeName) {
			t.Errorf("%q was accepted", name)
		}
	}
	for _, name := range []string{"a", "...", "COM", "COM0", "COM10", "console", "a:b?", "end.", "zażółć", ".hidden"} {
		if err := checkName(name, false); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"a:b", "a?", "end.", "end ", "a|b"} {
		if checkName(name, true) == nil {
			t.Errorf("%q was accepted for Windows", name)
		}
	}
}

func TestFold(t *testing.T) {
	if Fold("ZAŻÓŁĆ") != Fold("zaz\u0307ółć") || Fold("a") == Fold("b") {
		t.Fatal("unexpected folding")
	}
}

func openRoot(t *testing.T) (*os.Root, string) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, dir
}

func TestTempIsRemovedOnFailure(t *testing.T) {
	root, dir := openRoot(t)
	boom := errors.New("boom")
	_, err := WriteTemp(root, ".", TempOptions{}, func(w io.Writer) error {
		io.WriteString(w, "partial")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("left %v", entries)
	}
}

func TestPublishNeverOverwrites(t *testing.T) {
	root, dir := openRoot(t)
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	write := func(w io.Writer) error { _, err := io.WriteString(w, "new"); return err }
	temp, err := WriteTemp(root, ".", TempOptions{}, write)
	if err != nil {
		t.Fatal(err)
	}
	if err := temp.Publish("a"); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a")); string(b) != "old" {
		t.Fatal("overwritten")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("left %v", entries)
	}
}

func TestMakeDirsRefusesSymlinks(t *testing.T) {
	root, dir := openRoot(t)
	if err := os.Mkdir(filepath.Join(dir, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "link")); err != nil {
		t.Skip(err)
	}
	if MakeDirs(root, "link/sub") == nil {
		t.Fatal("passed through a symbolic link")
	}
	if err := MakeDirs(root, "real/a/b"); err != nil {
		t.Fatal(err)
	}
}

func TestModTime(t *testing.T) {
	for _, ms := range []int64{-1 << 62, 1 << 62} {
		if !ModTime(&ms).IsZero() {
			t.Errorf("%d was accepted", ms)
		}
	}
	if before := int64(-86400000); ModTime(&before).UnixMilli() != before {
		t.Fatal("a date before 1970 was refused")
	}
	ms := int64(1700000000123)
	if ModTime(nil) != (time.Time{}) || ModTime(&ms).UnixMilli() != ms {
		t.Fatal("wrong time")
	}
	if got := Modified(time.UnixMilli(ms)); got == nil || *got != ms {
		t.Fatalf("Modified = %v", got)
	}
	for _, seconds := range []int64{-1 << 60, 1 << 60} {
		if got := Modified(time.Unix(seconds, 0)); got != nil {
			t.Errorf("%d seconds became %d", seconds, *got)
		}
	}
}

func TestRemoveDirRefusesFiles(t *testing.T) {
	root, dir := openRoot(t)
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if RemoveDir(root, "f") == nil {
		t.Fatal("a file was removed")
	}
	if err := MakeDirs(root, "d/e"); err != nil {
		t.Fatal(err)
	}
	if RemoveDir(root, "d") == nil || RemoveDir(root, "d/e") != nil {
		t.Fatal("unexpected result for folders")
	}
	if err := RemoveDir(root, "d/e"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestMoveByLink(t *testing.T) {
	root, dir := openRoot(t)
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := moveByLink(root, "a", "b"); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if err := moveByLink(root, "a", "c"); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("%v", entries)
	}
}

// TestMoveNewKeepsConcurrentSave replaces the source atomically, as editors do, while it is moved.
func TestMoveNewKeepsConcurrentSave(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("needs an exclusive rename")
	}
	root, dir := openRoot(t)
	for i := range 3000 {
		from, to := fmt.Sprintf("f%d", i), fmt.Sprintf("t%d", i)
		for name, content := range map[string]string{from: "old", from + ".new": "NEW"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan error)
		go func() { done <- os.Rename(filepath.Join(dir, from+".new"), filepath.Join(dir, from)) }()
		moveErr := MoveNew(root, from, to)
		if err := errors.Join(moveErr, <-done); err != nil {
			t.Fatal(err)
		}
		a, _ := os.ReadFile(filepath.Join(dir, from))
		b, _ := os.ReadFile(filepath.Join(dir, to))
		if string(a) != "NEW" && string(b) != "NEW" {
			t.Fatalf("the new version was lost in round %d", i)
		}
		os.Remove(filepath.Join(dir, from))
		os.Remove(filepath.Join(dir, to))
	}
}

func TestTolerate(t *testing.T) {
	for _, err := range []error{syscall.EPERM, syscall.ENOTSUP, syscall.ENOSYS} {
		if tolerate(&fs.PathError{Op: "chmod", Path: "x", Err: err}) != nil {
			t.Errorf("%v stops a download", err)
		}
	}
	if tolerate(syscall.EIO) == nil {
		t.Error("an input/output error was ignored")
	}
}
