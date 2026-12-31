// Package crypto implements the Pavilion encryption protocol v1.
package crypto

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var (
	ErrUnsupportedVersion   = errors.New("unsupported version")
	ErrUnsupportedAlgorithm = errors.New("unsupported algorithm")
	ErrMalformed            = errors.New("malformed data")
	ErrDecrypt              = errors.New("decryption failed")
	ErrInvalidArgument      = errors.New("invalid argument")
	ErrPasswordParams       = errors.New("password derivation parameters outside the allowed range")
	ErrManifestMismatch     = errors.New("manifest differs from the server's chunk values")
	ErrMissingChunk         = errors.New("missing chunk")
	ErrRootMismatch         = errors.New("records root does not match the manifest")
	ErrUnsafeName           = errors.New("name is not safe to write to disk")
)

const KeySize = 32

// Key is any 32-byte symmetric secret; it formats as a redacted string.
type Key [KeySize]byte

func (Key) String() string   { return "[redacted]" }
func (Key) GoString() string { return "[redacted]" }

func NewKey() Key {
	var k Key
	rand.Read(k[:])
	return k
}

func KeyFromBytes(b []byte) (Key, error) {
	if len(b) != KeySize {
		return Key{}, fmt.Errorf("%w: key must be %d bytes", ErrMalformed, KeySize)
	}
	return Key(b), nil
}

type ID [16]byte

func NewID() ID {
	var id ID
	rand.Read(id[:])
	return id
}

func ParseID(s string) (ID, error) {
	var id ID
	if len(s) != 32 || strings.ToLower(s) != s {
		return ID{}, fmt.Errorf("%w: ID must be 32 lowercase hex characters", ErrMalformed)
	}
	if _, err := hex.Decode(id[:], []byte(s)); err != nil {
		return ID{}, fmt.Errorf("%w: ID must be 32 lowercase hex characters", ErrMalformed)
	}
	return id, nil
}

func (id ID) String() string { return hex.EncodeToString(id[:]) }

func (id ID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

func (id *ID) UnmarshalText(text []byte) error {
	parsed, err := ParseID(string(text))
	if err == nil {
		*id = parsed
	}
	return err
}

func EncodeBase64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func DecodeBase64(s string) ([]byte, error) {
	// The standard decoder silently skips line breaks.
	if strings.ContainsAny(s, "\r\n") {
		return nil, fmt.Errorf("%w: base64url", ErrMalformed)
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: base64url", ErrMalformed)
	}
	return b, nil
}

func derive(ikm []byte, info string) Key {
	b, err := hkdf.Key(sha256.New, ikm, nil, info, KeySize)
	if err != nil {
		panic(err)
	}
	return Key(b)
}

func AuthKey(master Key) Key         { return derive(master[:], "pavilion/v1/auth") }
func PasswordWrapKey(master Key) Key { return derive(master[:], "pavilion/v1/password-wrap") }
func RecoveryAuth(k RecoveryKey) Key { return derive(k[:], "pavilion/v1/recovery-auth") }
func RecoveryWrapKey(k RecoveryKey) Key {
	return derive(k[:], "pavilion/v1/recovery-wrap")
}
func NodeWrapKey(vaultKey Key) Key    { return derive(vaultKey[:], "pavilion/v1/node-wrap") }
func AccountWrapKey(vaultKey Key) Key { return derive(vaultKey[:], "pavilion/v1/account-wrap") }
func LinkWrapKey(linkSecret Key) Key  { return derive(linkSecret[:], "pavilion/v1/link-wrap") }

func ShareOwnerWrapKey(vaultKey Key) Key { return derive(vaultKey[:], "pavilion/v1/share-owner-wrap") }

// LinkPasswordWrapKey needs both the secret of the link and the master of its password.
func LinkPasswordWrapKey(linkSecret, master Key) Key {
	return derive(slices.Concat(linkSecret[:], master[:]), "pavilion/v1/link-password-wrap")
}

func LinkPasswordProof(linkSecret, master Key) Key {
	return derive(slices.Concat(linkSecret[:], master[:]), "pavilion/v1/link-password-proof")
}
