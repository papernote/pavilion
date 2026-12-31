// Package store keeps credentials and transfer state in a private configuration directory.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

const (
	credentialsFile    = "credentials.json"
	credentialsVersion = 2
)

var (
	ErrNotLoggedIn = errors.New("not logged in; run pavilion login")
	ErrLocked      = errors.New("another pavilion process is using this")
)

type Credentials struct {
	Version          int       `json:"version"`
	Server           string    `json:"server"`
	CAPEM            string    `json:"ca_pem,omitempty"`
	Token            string    `json:"token"`
	UserID           crypto.ID `json:"user_id"`
	Username         string    `json:"username"`
	DeviceID         crypto.ID `json:"device_id"`
	DeviceName       string    `json:"device_name"`
	DevicePrivateKey api.Bytes `json:"device_private_key"`
	AccountPublicKey api.Bytes `json:"account_public_key"`
	// VaultVersion is the vault the password opened, or 0 before it is proven.
	VaultVersion uint64 `json:"vault_version"`
	// VaultKeyHash is the SHA-256 of that vault's key.
	VaultKeyHash api.Bytes `json:"vault_key_hash"`
}

func (Credentials) String() string   { return "[redacted]" }
func (Credentials) GoString() string { return "[redacted]" }

// Dir is a configuration directory that only its owner can access.
type Dir struct{ path string }

// DefaultPath is used unless PAVILION_CONFIG_DIR is set.
func DefaultPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "pavilion"), nil
}

// Open creates the directory if needed and refuses one that others can access.
func Open(path string) (*Dir, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	for _, dir := range []string{path, filepath.Join(path, "uploads"), filepath.Join(path, "sync")} {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%s is not a directory", dir)
		}
		if err := checkPrivate(dir, info); err != nil {
			return nil, err
		}
	}
	return &Dir{path}, nil
}

func (d *Dir) Path(name string) string { return filepath.Join(d.path, filepath.FromSlash(name)) }

// ReadPrivate refuses files that other users could have read or replaced.
func (d *Dir) ReadPrivate(name string) ([]byte, error) {
	path := d.Path(name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if err := checkPrivate(path, info); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// WritePrivate replaces the file atomically with mode 0600.
func (d *Dir) WritePrivate(name string, data []byte) error {
	path := d.Path(name)
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func (d *Dir) LoadCredentials() (*Credentials, error) {
	data, err := d.ReadPrivate(credentialsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotLoggedIn
	}
	if err != nil {
		return nil, err
	}
	var c Credentials
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&c); err != nil {
		// The decoder error could quote part of a secret.
		return nil, fmt.Errorf("%s is damaged; run pavilion logout and log in again", d.Path(credentialsFile))
	}
	if c.Version != credentialsVersion {
		return nil, fmt.Errorf("%s was written by a different version of pavilion", d.Path(credentialsFile))
	}
	return &c, nil
}

func (d *Dir) SaveCredentials(c *Credentials) error {
	c.Version = credentialsVersion
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return d.WritePrivate(credentialsFile, data)
}

// Forget removes credentials with leftover copies, unfinished uploads and sync states.
func (d *Dir) Forget() error {
	err := os.Remove(d.Path(credentialsFile))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	for _, pattern := range []string{".tmp-*", "uploads/.tmp-*", "uploads/*", "sync/.tmp-*", "sync/*.json"} {
		files, _ := filepath.Glob(d.Path(pattern))
		for _, path := range files {
			if removeErr := os.Remove(path); !errors.Is(removeErr, fs.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}
	return err
}

// Is reports whether info describes this configuration directory.
func (d *Dir) Is(info fs.FileInfo) bool {
	own, err := os.Stat(d.path)
	return err == nil && os.SameFile(own, info)
}

// Contains reports whether path is this directory or lies inside it.
func (d *Dir) Contains(path string) bool {
	for {
		if info, err := os.Stat(path); err == nil && d.Is(info) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// Lock is released by Close, or by the operating system when the process ends.
type Lock struct{ f *os.File }

func (d *Dir) Lock(name string) (*Lock, error) {
	f, err := os.OpenFile(d.Path(name), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := LockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{f}, nil
}

func (l *Lock) Close() error { return l.f.Close() }
