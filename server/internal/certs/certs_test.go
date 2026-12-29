package certs

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGenerateRefusesToOverwrite(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "tls", "cert.pem"), filepath.Join(dir, "tls", "key.pem")
	if err := GenerateSelfSigned(cert, key, []string{"localhost", "::1"}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(key); info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %v", info.Mode())
	}
	if err := GenerateSelfSigned(cert, key, nil, time.Hour); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err = %v", err)
	}
	other := filepath.Join(dir, "other.pem")
	if err := GenerateSelfSigned(cert, other, nil, time.Hour); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(other); err == nil {
		t.Fatal("orphan key left behind")
	}
}

func TestReload(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	for i, name := range []string{"a", "b"} {
		if err := GenerateSelfSigned(path(name+".crt"), path(name+".key"), []string{"localhost"}, time.Duration(i+1)*24*time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	r, err := NewReloader(path("a.crt"), path("a.key"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	first := r.NotAfter()
	go r.Watch(t.Context(), 5*time.Millisecond)

	if err := os.Rename(path("b.crt"), path("a.crt")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if !r.NotAfter().Equal(first) {
		t.Fatal("a mismatched pair replaced the working certificate")
	}
	if err := os.Rename(path("b.key"), path("a.key")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); r.NotAfter().Equal(first); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("certificate was not reloaded")
		}
	}
}

func TestReloadAfterFixedPermissions(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read files of any mode")
	}
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	for i, name := range []string{"a", "b"} {
		if err := GenerateSelfSigned(path(name+".crt"), path(name+".key"), []string{"localhost"}, time.Duration(i+1)*24*time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	r, err := NewReloader(path("a.crt"), path("a.key"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	first := r.NotAfter()
	if err := errors.Join(os.Chmod(path("b.key"), 0), os.Rename(path("b.key"), path("a.key")), os.Rename(path("b.crt"), path("a.crt"))); err != nil {
		t.Fatal(err)
	}
	go r.Watch(t.Context(), 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if err := os.Chmod(path("a.key"), 0o600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); r.NotAfter().Equal(first); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("certificate was not reloaded")
		}
	}
}
