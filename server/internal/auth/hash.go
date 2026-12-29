package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	hashMemory  = 19456
	hashPasses  = 2
	hashThreads = 1
	hashLen     = 32
	hashSaltLen = 16
	hashWait    = 10 * time.Second
)

// ErrBusy means too many logins are being checked at once.
var ErrBusy = errors.New("too many logins at once")

var errMalformedHash = errors.New("stored password hash is malformed")

// dummyHash gives unknown users the same amount of work as real ones.
var dummyHash = encodeHash(make([]byte, hashSaltLen), make([]byte, hashLen))

// hasher bounds how many Argon2id computations hold memory at the same time.
type hasher struct{ slots chan struct{} }

func newHasher() hasher {
	return hasher{make(chan struct{}, min(runtime.NumCPU(), 4))}
}

func (h hasher) derive(ctx context.Context, key, salt []byte, passes, memory uint32, threads uint8, size uint32) ([]byte, error) {
	timer := time.NewTimer(hashWait)
	defer timer.Stop()
	select {
	case h.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, ErrBusy
	}
	defer func() { <-h.slots }()
	return argon2.IDKey(key, salt, passes, memory, threads, size), nil
}

func encodeHash(salt, sum []byte) string {
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, hashMemory, hashPasses, hashThreads, b64(salt), b64(sum))
}

func (h hasher) hash(ctx context.Context, key []byte) (string, error) {
	salt := randomBytes(hashSaltLen)
	sum, err := h.derive(ctx, key, salt, hashPasses, hashMemory, hashThreads, hashLen)
	if err != nil {
		return "", err
	}
	return encodeHash(salt, sum), nil
}

// verify uses the parameters stored in the hash, so they can be raised later.
func (h hasher) verify(ctx context.Context, encoded string, key []byte) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errMalformedHash
	}
	var memory, passes uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &threads); err != nil || passes == 0 || threads == 0 {
		return false, errMalformedHash
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[4])
	want, wantErr := base64.RawStdEncoding.DecodeString(parts[5])
	if saltErr != nil || wantErr != nil || len(want) == 0 {
		return false, errMalformedHash
	}
	got, err := h.derive(ctx, key, salt, passes, memory, threads, uint32(len(want)))
	if err != nil {
		return false, err
	}
	return equal(got, want), nil
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func newID() string { return hex.EncodeToString(randomBytes(16)) }

func newToken() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func digest(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}

func equal(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }
