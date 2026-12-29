package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	idA = "aabb0000000000000000000000000001"
	idB = "aabb0000000000000000000000000002"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	s, err := New(filepath.Join(dir, "objects"), filepath.Join(dir, "uploads"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func begin(t *testing.T, s *Store, id string) {
	t.Helper()
	if err := s.Begin(id); err != nil {
		t.Fatal(err)
	}
}

func put(s *Store, id string, index int, body string) error {
	return write(s, id, index, strings.NewReader(body), int64(len(body)), sha256.Sum256([]byte(body)))
}

func write(s *Store, id string, index int, r io.Reader, size int64, sum [32]byte) error {
	c, err := s.Stage(r, size, sum)
	if err != nil {
		return err
	}
	defer c.Discard()
	return c.Publish(id, index)
}

func read(t *testing.T, s *Store, id string, index int) string {
	t.Helper()
	f, size, err := s.OpenChunk(id, index)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || int64(len(data)) != size {
		t.Fatalf("size = %d, err = %v", size, err)
	}
	return string(data)
}

func assertNoTemp(t *testing.T, s *Store) {
	t.Helper()
	for _, root := range []string{s.objects, s.uploads} {
		if left, _ := os.ReadDir(filepath.Join(root, tmpDir)); len(left) != 0 {
			t.Fatalf("temporary files left in %s: %v", root, left)
		}
	}
}

func TestRejectsUnsafeIDs(t *testing.T) {
	s := newStore(t)
	for _, id := range []string{"", "..", "../../../../etc/passwd", strings.ToUpper(idA), idA + "0", idA[:31], idA[:31] + "/", idA[:31] + "\x00", "aabb/../../../../../../../../../x"} {
		_, _, openErr := s.OpenChunk(id, 0)
		for name, err := range map[string]error{
			"begin": s.Begin(id), "write": put(s, id, 0, "x"), "commit": s.Commit(id, []int64{1}),
			"open": openErr, "reopen": s.Reopen(id), "delete": s.Delete(id), "abort": s.Abort(id),
		} {
			if !errors.Is(err, ErrInvalidID) {
				t.Fatalf("%s(%q) = %v", name, id, err)
			}
		}
	}
	begin(t, s, idA)
	if err := put(s, idA, -1, "x"); !errors.Is(err, ErrInvalidID) {
		t.Fatalf("negative index: %v", err)
	}
}

func TestLifecycle(t *testing.T) {
	s := newStore(t)
	if err := put(s, idA, 0, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("write without begin: %v", err)
	}
	begin(t, s, idA)
	begin(t, s, idA)
	for i, body := range []string{"zero", "one", "replaced"} {
		if err := put(s, idA, min(i, 1), body); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Begin(idA); !errors.Is(err, ErrExists) {
		t.Fatalf("begin over chunks: %v", err)
	}
	if _, _, err := s.OpenChunk(idA, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("uncommitted chunk is readable: %v", err)
	}
	for _, sizes := range [][]int64{nil, {4}, {4, 8, 1}, {4, 7}} {
		if err := s.Commit(idA, sizes); !errors.Is(err, ErrIncomplete) {
			t.Fatalf("commit with %v: %v", sizes, err)
		}
	}
	for range 2 {
		if err := s.Commit(idA, []int64{4, 8}); err != nil {
			t.Fatal(err)
		}
	}
	if read(t, s, idA, 0) != "zero" || read(t, s, idA, 1) != "replaced" {
		t.Fatal("wrong contents")
	}
	if _, err := os.Stat(filepath.Join(s.objects, "aa", "bb", idA, "1")); err != nil {
		t.Fatal(err)
	}
	if err := put(s, idA, 0, "tamper"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("write after commit: %v", err)
	}
	if err := s.Begin(idA); !errors.Is(err, ErrExists) {
		t.Fatalf("begin after commit: %v", err)
	}
	u, err := s.Usage(t.Context())
	if err != nil || u != (Usage{ObjectBytes: 12, Objects: 1}) {
		t.Fatalf("usage = %+v, err = %v", u, err)
	}
	for range 2 {
		if err := s.Delete(idA); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.OpenChunk(idA, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted chunk: %v", err)
	}
	assertNoTemp(t, s)
}

type failingReader struct{ r io.Reader }

func (f failingReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func TestFailedWriteKeepsPreviousChunk(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	if err := put(s, idA, 0, "good"); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("evil"))
	for name, tc := range map[string]struct {
		r    io.Reader
		size int64
		sum  [32]byte
		want error
	}{
		"interrupted": {failingReader{strings.NewReader("ev")}, 4, sum, io.ErrUnexpectedEOF},
		"short":       {strings.NewReader("ev"), 4, sum, ErrSize},
		"long":        {strings.NewReader("evil!"), 4, sum, ErrSize},
		"checksum":    {strings.NewReader("evil"), 4, sha256.Sum256(nil), ErrChecksum},
	} {
		if err := write(s, idA, 0, tc.r, tc.size, tc.sum); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	assertNoTemp(t, s)
	if err := s.Commit(idA, []int64{4}); err != nil {
		t.Fatal(err)
	}
	if read(t, s, idA, 0) != "good" {
		t.Fatal("previous chunk was damaged")
	}
}

func TestCommitAcrossFilesystems(t *testing.T) {
	s := newStore(t)
	s.rename = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	begin(t, s, idA)
	for i, body := range []string{"zero", "one"} {
		if err := put(s, idA, i, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Commit(idA, []int64{4, 3}); err != nil {
		t.Fatal(err)
	}
	if read(t, s, idA, 0) != "zero" || read(t, s, idA, 1) != "one" {
		t.Fatal("wrong contents")
	}
	if exists(s.uploadDir(idA)) {
		t.Fatal("upload directory left behind")
	}
	assertNoTemp(t, s)
}

func TestReopen(t *testing.T) {
	for name, rename := range map[string]func(string, string) error{
		"same filesystem": os.Rename,
		"across": func(from, to string) error {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			s.rename = rename
			if err := s.Reopen(idA); !errors.Is(err, ErrNotFound) {
				t.Fatalf("missing content: %v", err)
			}
			begin(t, s, idA)
			if err := errors.Join(put(s, idA, 0, "old"), s.Commit(idA, []int64{3}), s.Reopen(idA)); err != nil {
				t.Fatal(err)
			}
			if exists(s.objectDir(idA)) {
				t.Fatal("object left behind")
			}
			if err := errors.Join(put(s, idA, 0, "newer"), s.Commit(idA, []int64{5})); err != nil {
				t.Fatal(err)
			}
			if read(t, s, idA, 0) != "newer" {
				t.Fatal("wrong contents")
			}
			assertNoTemp(t, s)
		})
	}
}

func TestReopenKeepsBothCopies(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	if err := errors.Join(put(s, idA, 0, "old"), s.Commit(idA, []int64{3}), os.CopyFS(s.uploadDir(idA), os.DirFS(s.objectDir(idA)))); err != nil {
		t.Fatal(err)
	}
	if err := put(s, idA, 0, "new"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("write beside a committed object: %v", err)
	}
	if err := s.Reopen(idA); !errors.Is(err, ErrExists) {
		t.Fatalf("reopen: %v", err)
	}
	if err := s.Commit(idA, []int64{3}); err != nil {
		t.Fatal(err)
	}
	if read(t, s, idA, 0) != "old" || exists(s.uploadDir(idA)) {
		t.Fatal("wrong state after the repeated commit")
	}
	assertNoTemp(t, s)
}

func TestInterruptedDeletionIsFinished(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	if err := errors.Join(put(s, idA, 0, "data"), s.Commit(idA, []int64{4})); err != nil {
		t.Fatal(err)
	}
	// A crash after the rename leaves both kinds of directories; only one was deleted by a person.
	tmp := filepath.Join(s.objects, tmpDir)
	deleted, copied := filepath.Join(tmp, deletedPrefix+idA), filepath.Join(tmp, "move-1")
	for _, dir := range []string{deleted, copied} {
		if err := os.CopyFS(dir, os.DirFS(s.objectDir(idA))); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CleanDeleted(); err != nil {
		t.Fatal(err)
	}
	if exists(deleted) || !exists(copied) || !s.HasObject(idA) {
		t.Fatal("wrong directories removed")
	}
	if err := os.CopyFS(deleted, os.DirFS(s.objectDir(idA))); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(idA); err != nil || s.HasObject(idA) || exists(deleted) {
		t.Fatalf("delete beside a leftover: %v", err)
	}
}

func TestMatches(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	if err := errors.Join(put(s, idA, 0, "data"), s.Commit(idA, []int64{4})); err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]bool{"data": true, "date": false, "dat": false} {
		if got, err := s.Matches(idA, 0, int64(len(body)), sha256.Sum256([]byte(body))); err != nil || got != want {
			t.Errorf("%q: %v, %v", body, got, err)
		}
	}
	if got, err := s.Matches(idA, 1, 4, sha256.Sum256(nil)); err != nil || got {
		t.Errorf("missing chunk: %v, %v", got, err)
	}
}

func TestBeginRefreshesLeftoverDirectory(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	age(t, s.uploadDir(idA), 48*time.Hour)
	begin(t, s, idA)
	res, err := s.SweepUploads(t.Context(), func(context.Context, string) (bool, error) { return false, nil })
	if err != nil || res.Uploads != 0 {
		t.Fatalf("new upload was swept: %+v, %v", res, err)
	}
}

func age(t *testing.T, path string, d time.Duration) {
	t.Helper()
	at := time.Now().Add(-d)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestCommitResetsAge(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	if err := put(s, idA, 0, "x"); err != nil {
		t.Fatal(err)
	}
	age(t, s.uploadDir(idA), 48*time.Hour)
	if err := s.Commit(idA, []int64{1}); err != nil {
		t.Fatal(err)
	}
	if at, err := s.ObjectTime(idA); err != nil || time.Since(at) > time.Minute {
		t.Fatalf("time = %v, %v", at, err)
	}
}

func TestSweep(t *testing.T) {
	s := newStore(t)
	const used, orphan, young = idA, idB, "ccdd0000000000000000000000000003"
	for _, id := range []string{used, orphan, young} {
		begin(t, s, id)
		if err := put(s, id, 0, "x"); err != nil {
			t.Fatal(err)
		}
		if err := s.Commit(id, []int64{1}); err != nil {
			t.Fatal(err)
		}
	}
	const staleUpload = "eeff0000000000000000000000000004"
	begin(t, s, staleUpload)
	temp := filepath.Join(s.uploads, tmpDir, "chunk-crashed")
	foreign := filepath.Join(s.objects, "aa", "bb", "notes")
	os.WriteFile(temp, []byte("x"), 0o600)
	os.Mkdir(foreign, 0o700)
	for _, p := range []string{s.objectDir(used), s.objectDir(orphan), s.uploadDir(staleUpload), temp, foreign} {
		age(t, p, 25*time.Hour)
	}
	age(t, s.objectDir(young), 23*time.Hour)

	boom := errors.New("boom")
	if _, err := s.SweepUploads(t.Context(), func(context.Context, string) (bool, error) { return false, boom }); !errors.Is(err, boom) {
		t.Fatalf("lookup failure: %v", err)
	}
	if !exists(s.objectDir(orphan)) {
		t.Fatal("removed content without a reference answer")
	}

	res, err := s.SweepUploads(t.Context(), func(context.Context, string) (bool, error) { return false, nil })
	if err != nil || res != (SweepResult{Uploads: 1, TempFiles: 1}) {
		t.Fatalf("result = %+v, err = %v", res, err)
	}
	for path, want := range map[string]bool{
		s.objectDir(used): true, s.objectDir(young): true, foreign: true,
		s.objectDir(orphan): true, s.uploadDir(staleUpload): false, temp: false,
	} {
		if exists(path) != want {
			t.Errorf("exists(%s) = %v", path, !want)
		}
	}
}

func TestConcurrentReplacementIsAtomic(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if err := put(s, idA, 0, strings.Repeat(string(rune('a'+i)), 64<<10)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := s.Commit(idA, []int64{64 << 10}); err != nil {
		t.Fatal(err)
	}
	got := []byte(read(t, s, idA, 0))
	if len(got) != 64<<10 || len(bytes.Trim(got, string(got[:1]))) != 0 {
		t.Fatal("chunk mixes two writes")
	}
}

func TestSlowCommitBlocksOnlyItsContent(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	started, finish := make(chan struct{}), make(chan struct{})
	s.rename = func(from, to string) error {
		close(started)
		<-finish
		return os.Rename(from, to)
	}
	done := make(chan error, 1)
	go func() {
		unlock := s.LockContent(idA)
		err := s.Commit(idA, nil)
		unlock()
		done <- err
	}()
	<-started
	// More IDs than any fixed number of shared locks would have.
	others := make(chan struct{})
	go func() {
		defer close(others)
		for i := range 300 {
			id := fmt.Sprintf("%032x", i)
			unlock := s.LockContent(id)
			if err := errors.Join(s.Begin(id), put(s, id, 0, "x"), s.Abort(id)); err != nil {
				t.Error(err)
			}
			unlock()
		}
	}()
	select {
	case <-others:
	case <-time.After(20 * time.Second):
		t.Error("another content had to wait")
	}
	close(finish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-others
	if len(s.locks.held)+len(s.content.held) != 0 {
		t.Fatal("unused locks were kept")
	}
}

func TestUnmountedStorageIsNotAMissingFile(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	if err := errors.Join(put(s, idA, 0, "x"), s.SetInstance(idB)); err != nil {
		t.Fatal(err)
	}
	if got, err := View(s.objects, s.uploads).Instance(); err != nil || got != idB {
		t.Fatalf("instance = %q, %v", got, err)
	}
	if _, _, err := s.OpenChunk(idA, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing chunk: %v", err)
	}
	if err := os.Remove(filepath.Join(s.objects, marker)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.OpenChunk(idA, 0); !errors.Is(err, ErrDetached) {
		t.Fatalf("open: %v", err)
	}
	if err := s.Commit(idA, []int64{1}); !errors.Is(err, ErrDetached) {
		t.Fatalf("commit: %v", err)
	}
}

func TestCleanTemp(t *testing.T) {
	s := newStore(t)
	begin(t, s, idA)
	if err := errors.Join(put(s, idA, 0, "x"),
		os.WriteFile(filepath.Join(s.uploads, tmpDir, "chunk-1"), nil, 0o600),
		s.CleanTemp()); err != nil {
		t.Fatal(err)
	}
	assertNoTemp(t, s)
	if err := s.Commit(idA, []int64{1}); err != nil {
		t.Fatal(err)
	}
}
