package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"slices"
	"strings"
)

// RecoveryKey formats as a redacted string; use Display to show it to the user.
type RecoveryKey [20]byte

func (RecoveryKey) String() string   { return "[redacted]" }
func (RecoveryKey) GoString() string { return "[redacted]" }

func NewRecoveryKey() RecoveryKey {
	var k RecoveryKey
	rand.Read(k[:])
	return k
}

func (k RecoveryKey) Display() string {
	return groupsOfFour(base32.StdEncoding.EncodeToString(k[:]))
}

func ParseRecoveryKey(s string) (RecoveryKey, error) {
	var compact []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '-' || (c >= '\t' && c <= '\r'):
			continue
		case c >= 'a' && c <= 'z':
			c -= 'a' - 'A'
		}
		if c < '2' || c > 'Z' {
			return RecoveryKey{}, fmt.Errorf("%w: recovery key", ErrMalformed)
		}
		compact = append(compact, c)
	}
	if len(compact) != 32 {
		return RecoveryKey{}, fmt.Errorf("%w: recovery key", ErrMalformed)
	}
	b, err := base32.StdEncoding.DecodeString(string(compact))
	if err != nil || len(b) != 20 {
		return RecoveryKey{}, fmt.Errorf("%w: recovery key", ErrMalformed)
	}
	return RecoveryKey(b), nil
}

func AccountFingerprint(userID ID, account PublicKey) string {
	sum := sha256.Sum256(slices.Concat([]byte("pavilion/v1/account-fingerprint"), userID[:], account.Bytes()))
	return groupsOfFour(base32.StdEncoding.EncodeToString(sum[:])[:32])
}

func groupsOfFour(s string) string {
	var groups []string
	for ; len(s) > 0; s = s[4:] {
		groups = append(groups, s[:4])
	}
	return strings.Join(groups, "-")
}
