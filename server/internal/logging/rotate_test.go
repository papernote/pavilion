package logging

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.log")
	r, err := openRotating(path, 10, 2, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"11111\n", "22222\n", "33333\n", "44444\n"} {
		if _, err := r.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{path: "44444\n", path + ".1": "33333\n", path + ".2": "22222\n"} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", name, got, err)
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("too many files kept: %v", err)
	}
}

func TestFailedRotationIsLimitedAndRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "p.log")
		var stderr bytes.Buffer
		r, err := openRotating(path, 10, 2, &stderr)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		write := func(line string) {
			t.Helper()
			if n, err := r.Write([]byte(line)); n != len(line) || err != nil {
				t.Fatalf("write = %d, %v", n, err)
			}
		}
		content := func(name, want string) {
			t.Helper()
			if got, err := os.ReadFile(name); err != nil || string(got) != want {
				t.Fatalf("%s = %q, %v, want %q", name, got, err, want)
			}
		}
		write("11111\n")
		write("22222\n")
		if err := os.Mkdir(path+".new", 0o700); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			for range 10 {
				write("33333\n")
			}
			time.Sleep(2 * retryRotate)
		}
		content(path, "22222\n33333\n33333\n")
		content(path+".1", "11111\n")
		if n := strings.Count(stderr.String(), "\n"); n != 1 || !strings.Contains(stderr.String(), "cannot be rotated") {
			t.Fatalf("%d lines on stderr: %s", n, stderr.String())
		}

		if err := os.Remove(path + ".new"); err != nil {
			t.Fatal(err)
		}
		write("44444\n")
		content(path, "44444\n")
		content(path+".1", "22222\n33333\n33333\n")
		if !strings.Contains(stderr.String(), "dropped_lines=48") {
			t.Fatalf("stderr = %s", stderr.String())
		}
	})
}

func TestRepeatedPartialRotationsKeepOldLogs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "p.log")
		r, err := openRotating(path, 10, 3, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if err := os.WriteFile(path+".1", []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		// A folder in the third place makes the first move fail each time.
		if err := os.MkdirAll(filepath.Join(path+".3", "x"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".2", []byte("older"), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 10 {
			r.Write([]byte("11111\n"))
			time.Sleep(2 * retryRotate)
		}
		for name, want := range map[string]string{path + ".1": "old", path + ".2": "older"} {
			if got, err := os.ReadFile(name); err != nil || string(got) != want {
				t.Errorf("%s = %q, %v", name, got, err)
			}
		}
	})
}
