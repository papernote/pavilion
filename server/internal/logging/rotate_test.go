package logging

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.log")
	r, err := openRotating(path, 10, 2)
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

func TestFailedRotationKeepsLogs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.log")
	r, err := openRotating(path, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.Write([]byte("11111\n"))
	r.Write([]byte("22222\n"))
	if err := os.Mkdir(path+".new", 0o700); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := r.Write([]byte("33333\n")); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{path: "22222\n33333\n33333\n33333\n", path + ".1": "11111\n"} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v", name, got, err)
		}
	}
}
