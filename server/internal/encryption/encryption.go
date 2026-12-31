// Package encryption checks the structure of envelopes; it has no keys and never decrypts.
package encryption

import (
	"crypto/ecdh"
	"crypto/mlkem"
	"errors"
	"fmt"
)

const (
	KeyLen       = 32
	pointLen     = 65
	PublicKeyLen = pointLen + mlkem.EncapsulationKeySize1024

	version      = 0x01
	algSymmetric = 0x01
	algHPKE      = 0x03

	symmetricOverhead = 2 + 12 + 16
	hpkeLen           = 2 + mlkem.CiphertextSize1024 + pointLen + KeyLen + 16
	maxMetadata       = 64 << 10
	maxPrivateKey     = 512
	safeHeaderLen     = 2048
	maxSafeIndex      = 16 << 20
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

func ValidMetadata(b []byte) error { return bounded(b, maxMetadata) }

// Fixed length hides the length of the safe name.
func ValidSafeHeader(b []byte) error { return ValidSymmetric(b, safeHeaderLen) }

func ValidSafeIndex(b []byte) error { return bounded(b, symmetricOverhead+maxSafeIndex) }

// The length of the PKCS#8 DER part varies, hence the bound.
func ValidPrivateKey(b []byte) error { return bounded(b, symmetricOverhead+maxPrivateKey) }

func ValidHPKE(b []byte) error {
	if err := header(b, algHPKE); err != nil {
		return err
	}
	if len(b) != hpkeLen {
		return fmt.Errorf("envelope must be %d bytes", hpkeLen)
	}
	return validPoint(b[2+mlkem.CiphertextSize1024:][:pointLen])
}

func validPoint(b []byte) error {
	if _, err := ecdh.P256().NewPublicKey(b); err != nil {
		return errors.New("public key is not a valid P-256 point")
	}
	return nil
}

func ValidPublicKey(b []byte) error {
	if len(b) != PublicKeyLen {
		return fmt.Errorf("public key must be %d bytes", PublicKeyLen)
	}
	if _, err := mlkem.NewEncapsulationKey1024(b[pointLen:]); err != nil {
		return errors.New("public key is not a valid ML-KEM-1024 key")
	}
	return validPoint(b[:pointLen])
}
