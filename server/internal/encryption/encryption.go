// Package encryption checks the structure of envelopes; it has no keys and never decrypts.
package encryption

import (
	"crypto/ecdh"
	"errors"
	"fmt"
)

const (
	KeyLen       = 32
	PublicKeyLen = 65

	version      = 0x01
	algSymmetric = 0x01
	algHPKE      = 0x02

	symmetricOverhead = 2 + 12 + 16
	hpkeLen           = 2 + PublicKeyLen + KeyLen + 16
	maxMetadata       = 64 << 10
	maxPrivateKey     = 512
)

var errVersion = errors.New("unsupported envelope version")
var errAlgorithm = errors.New("unsupported envelope algorithm")

func header(b []byte, alg byte) error {
	if len(b) < 2 {
		return errors.New("envelope is too short")
	}
	if b[0] != version {
		return errVersion
	}
	if b[1] != alg {
		return errAlgorithm
	}
	return nil
}

// ValidSymmetric checks a symmetric envelope around exactly plaintextLen bytes.
func ValidSymmetric(b []byte, plaintextLen int) error {
	if err := header(b, algSymmetric); err != nil {
		return err
	}
	if len(b) != symmetricOverhead+plaintextLen {
		return fmt.Errorf("envelope must be %d bytes", symmetricOverhead+plaintextLen)
	}
	return nil
}

func bounded(b []byte, limit int) error {
	if err := header(b, algSymmetric); err != nil {
		return err
	}
	if len(b) <= symmetricOverhead || len(b) > limit {
		return fmt.Errorf("envelope must be longer than %d and at most %d bytes", symmetricOverhead, limit)
	}
	return nil
}

// ValidMetadata checks a metadata envelope of at most 64 KiB.
func ValidMetadata(b []byte) error { return bounded(b, maxMetadata) }

// ValidPrivateKey checks an envelope around a PKCS#8 key, whose DER length may vary.
func ValidPrivateKey(b []byte) error { return bounded(b, symmetricOverhead+maxPrivateKey) }

// ValidHPKE checks an HPKE envelope around a 32-byte key, including its encapsulated point.
func ValidHPKE(b []byte) error {
	if err := header(b, algHPKE); err != nil {
		return err
	}
	if len(b) != hpkeLen {
		return fmt.Errorf("envelope must be %d bytes", hpkeLen)
	}
	return ValidPublicKey(b[2 : 2+PublicKeyLen])
}

// ValidPublicKey checks an uncompressed P-256 point that lies on the curve.
func ValidPublicKey(b []byte) error {
	if len(b) != PublicKeyLen {
		return fmt.Errorf("public key must be %d bytes", PublicKeyLen)
	}
	if _, err := ecdh.P256().NewPublicKey(b); err != nil {
		return errors.New("public key is not a valid P-256 point")
	}
	return nil
}
