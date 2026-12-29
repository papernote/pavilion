package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCredentialsRoundTrip(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.LoadCredentials(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatal(err)
	}
	c := &Credentials{Token: "secret-token", DevicePrivateKey: []byte{1}, AccountPublicKey: []byte{2}, VaultVersion: 3}
	if err := d.SaveCredentials(c); err != nil {
		t.Fatal(err)
	}
	got, err := d.LoadCredentials()
	if err != nil || got.Token != c.Token || got.VaultVersion != 3 || string(got.DevicePrivateKey) != "\x01" {
		t.Fatalf("%v", err)
	}
	for _, format := range []string{"%v", "%+v", "%#v"} {
		if s := fmt.Sprintf(format, *c) + fmt.Sprintf(format, c); strings.Contains(s, "secret-token") {
			t.Fatalf("%s prints the token", format)
		}
	}
	if err := d.WritePrivate(credentialsFile, []byte(`{"version":1,"token":"secret-token`)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.LoadCredentials(); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
}

func TestReadPrivateRefusesSymlinks(t *testing.T) {
	d, err := Open(t.TempDir() + "/c")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, d.Path(credentialsFile)); err != nil {
		t.Skip(err)
	}
	if _, err := d.LoadCredentials(); err == nil {
		t.Fatal("a symbolic link was followed")
	}
}

func TestLockIsExclusive(t *testing.T) {
	d, err := Open(t.TempDir() + "/c")
	if err != nil {
		t.Fatal(err)
	}
	first, err := d.Lock("x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Lock("x"); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	first.Close()
	second, err := d.Lock("x")
	if err != nil {
		t.Fatal(err)
	}
	second.Close()
}
