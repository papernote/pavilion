package crypto

import (
	"crypto/rand"
	"fmt"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

const (
	PasswordSaltSize      = 16
	MinPasswordCharacters = 12
)

// PasswordParams are the Argon2id cost parameters; Memory is in KiB.
type PasswordParams struct {
	Memory      uint32
	Time        uint32
	Parallelism uint32
}

func DefaultPasswordParams() PasswordParams {
	return PasswordParams{Memory: 65536, Time: 3, Parallelism: 1}
}

func (p PasswordParams) Validate() error {
	if p.Memory < 65536 || p.Memory > 262144 ||
		p.Time < 3 || p.Time > 10 ||
		p.Parallelism < 1 || p.Parallelism > 4 {
		return ErrPasswordParams
	}
	return nil
}

func NewPasswordSalt() []byte {
	salt := make([]byte, PasswordSaltSize)
	rand.Read(salt)
	return salt
}

// CheckNewPassword applies the client rules for choosing a password.
func CheckNewPassword(password string) error {
	if !utf8.ValidString(password) {
		return fmt.Errorf("%w: password is not valid UTF-8", ErrInvalidArgument)
	}
	if utf8.RuneCountInString(password) < MinPasswordCharacters {
		return fmt.Errorf("%w: password needs at least %d characters", ErrInvalidArgument, MinPasswordCharacters)
	}
	return nil
}

func DeriveMaster(password string, salt []byte, params PasswordParams) (Key, error) {
	if err := params.Validate(); err != nil {
		return Key{}, err
	}
	if len(salt) != PasswordSaltSize {
		return Key{}, fmt.Errorf("%w: salt must be %d bytes", ErrPasswordParams, PasswordSaltSize)
	}
	if !utf8.ValidString(password) {
		return Key{}, fmt.Errorf("%w: password is not valid UTF-8", ErrInvalidArgument)
	}
	normalized := norm.NFKC.Bytes([]byte(password))
	return Key(argon2.IDKey(normalized, salt, params.Time, params.Memory, uint8(params.Parallelism), KeySize)), nil
}
