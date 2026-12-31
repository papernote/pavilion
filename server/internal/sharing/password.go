package sharing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json/v2"
	"fmt"
	"time"

	"pavilion/server/internal/files"
	"pavilion/server/internal/users"
)

// accessLife covers long downloads; clients prove the password again by themselves afterwards.
const accessLife = 12 * time.Hour

var (
	errWrongPassword = files.Errorf(files.Forbidden, "the password is not correct")
	errProven        = files.Errorf(files.Invalid, "the password is proven")
)

// Password lets the server check a visitor; Proof depends on the secret of the link too, so nobody can guess from it.
type Password struct {
	KDF   users.KDF
	Proof []byte
}

type storedPassword struct {
	kdf  users.KDF
	hash []byte
}

// LockedError says that the visitor has to prove the password first.
type LockedError struct{ KDF users.KDF }

func (*LockedError) Error() string { return "this link needs a password" }

// columns returns what the table stores, or two nulls without a password.
func (p *Password) columns() (kdf any, hash any, err error) {
	if p == nil {
		return nil, nil, nil
	}
	raw, err := json.Marshal(p.KDF)
	return string(raw), hashProof(p.Proof), err
}

func (p *Password) same(stored *storedPassword) bool {
	if p == nil || stored == nil {
		return p == nil && stored == nil
	}
	return p.KDF.Equal(stored.kdf) && bytes.Equal(hashProof(p.Proof), stored.hash)
}

func parsePassword(kdf *string, hash []byte) (*storedPassword, error) {
	if kdf == nil {
		return nil, nil
	}
	p := &storedPassword{hash: hash}
	return p, json.Unmarshal([]byte(*kdf), &p.kdf)
}

func hashProof(proof []byte) []byte {
	sum := sha256.Sum256(proof)
	return sum[:]
}

// Unlock returns a token that opens the link until it expires.
func (s *Service) Unlock(ctx context.Context, id string, proof []byte) ([]byte, error) {
	err := s.public(ctx, s.db.Read(), id, "", func(r Received) error {
		switch {
		case r.password == nil:
			return errGone
		case !hmac.Equal(r.password.hash, hashProof(proof)):
			return errWrongPassword
		}
		return errProven
	}, &contentReceiver{})
	if err != errProven {
		return nil, err
	}
	return s.accessToken(id, time.Now().Add(accessLife).Unix()), nil
}

func (s *Service) accessToken(id string, expires int64) []byte {
	mac := hmac.New(sha256.New, s.accessKey)
	fmt.Fprintf(mac, "%s|%d", id, expires)
	return mac.Sum(binary.BigEndian.AppendUint64(nil, uint64(expires)))
}

func (s *Service) checkAccess(token []byte) func(Received) error {
	return func(r Received) error {
		if r.password == nil {
			return nil
		}
		if len(token) == 8+sha256.Size {
			expires := int64(binary.BigEndian.Uint64(token))
			if expires > time.Now().Unix() && hmac.Equal(token, s.accessToken(r.ID, expires)) {
				return nil
			}
		}
		return &LockedError{r.password.kdf}
	}
}
