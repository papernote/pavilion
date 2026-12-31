package crypto

import (
	"bytes"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"

	"github.com/cloudflare/circl/hpke"
)

const (
	pointSize        = 65
	PublicKeySize    = pointSize + mlkem.EncapsulationKeySize1024
	hpkeEnvelopeSize = 2 + mlkem.CiphertextSize1024 + pointSize + KeySize + 16
	pskID            = "pavilion/v1/ml-kem-1024"
)

var hpkeSuite = hpke.NewSuite(hpke.KEM_P256_HKDF_SHA256, hpke.KDF_HKDF_SHA256, hpke.AEAD_AES256GCM)

// PublicKey is a validated pair of P-256 and ML-KEM-1024 public keys; the zero value is not usable.
type PublicKey struct {
	key *ecdh.PublicKey
	kem *mlkem.EncapsulationKey1024
}

func ParsePublicKey(b []byte) (PublicKey, error) {
	if len(b) != PublicKeySize {
		return PublicKey{}, fmt.Errorf("%w: public key must be %d bytes", ErrMalformed, PublicKeySize)
	}
	key, err := ecdh.P256().NewPublicKey(b[:pointSize])
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: P-256 public key", ErrMalformed)
	}
	kem, err := mlkem.NewEncapsulationKey1024(b[pointSize:])
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: ML-KEM public key", ErrMalformed)
	}
	return PublicKey{key, kem}, nil
}

func (p PublicKey) Bytes() []byte { return append(p.key.Bytes(), p.kem.Bytes()...) }

func (p PublicKey) Equal(other PublicKey) bool {
	return p.key != nil && other.key != nil && bytes.Equal(p.Bytes(), other.Bytes())
}

// PrivateKey is a pair of P-256 and ML-KEM-1024 private keys; it formats as a redacted string.
type PrivateKey struct {
	key *ecdh.PrivateKey
	kem *mlkem.DecapsulationKey1024
}

func (PrivateKey) String() string   { return "[redacted]" }
func (PrivateKey) GoString() string { return "[redacted]" }

func NewPrivateKey() (PrivateKey, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return PrivateKey{}, err
	}
	kem, err := mlkem.GenerateKey1024()
	if err != nil {
		return PrivateKey{}, err
	}
	return PrivateKey{key, kem}, nil
}

func (k PrivateKey) Public() PublicKey { return PublicKey{k.key.PublicKey(), k.kem.EncapsulationKey()} }

// Marshal returns the ML-KEM seed followed by the P-256 key as PKCS#8.
func (k PrivateKey) Marshal() ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(k.key)
	if err != nil {
		return nil, err
	}
	return append(k.kem.Bytes(), der...), nil
}

type pkcs8Info struct {
	Version    int
	Algorithm  pkix.AlgorithmIdentifier
	PrivateKey []byte
}

type sec1PrivateKey struct {
	Version    int
	PrivateKey []byte
	Curve      asn1.ObjectIdentifier `asn1:"optional,explicit,tag:0"`
	PublicKey  asn1.BitString        `asn1:"optional,explicit,tag:1"`
}

// ParsePrivateKey rejects keys whose embedded P-256 public key is missing or does not match.
func ParsePrivateKey(b []byte) (PrivateKey, error) {
	if len(b) < mlkem.SeedSize {
		return PrivateKey{}, fmt.Errorf("%w: private key too short", ErrMalformed)
	}
	kem, err := mlkem.NewDecapsulationKey1024(b[:mlkem.SeedSize])
	if err != nil {
		return PrivateKey{}, fmt.Errorf("%w: ML-KEM private key", ErrMalformed)
	}
	der := b[mlkem.SeedSize:]
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return PrivateKey{}, fmt.Errorf("%w: PKCS#8 private key", ErrMalformed)
	}
	ec, ok := parsed.(interface {
		ECDH() (*ecdh.PrivateKey, error)
	})
	if !ok {
		return PrivateKey{}, fmt.Errorf("%w: private key is not P-256", ErrMalformed)
	}
	key, err := ec.ECDH()
	if err != nil || key.Curve() != ecdh.P256() {
		return PrivateKey{}, fmt.Errorf("%w: private key is not P-256", ErrMalformed)
	}

	// The x509 parser ignores the embedded public key and trailing data, so both are checked here.
	var outer pkcs8Info
	if rest, err := asn1.Unmarshal(der, &outer); err != nil || len(rest) != 0 {
		return PrivateKey{}, fmt.Errorf("%w: PKCS#8 private key", ErrMalformed)
	}
	var inner sec1PrivateKey
	if rest, err := asn1.Unmarshal(outer.PrivateKey, &inner); err != nil || len(rest) != 0 {
		return PrivateKey{}, fmt.Errorf("%w: PKCS#8 private key", ErrMalformed)
	}
	if inner.PublicKey.BitLength == 0 {
		return PrivateKey{}, fmt.Errorf("%w: private key has no embedded public key", ErrMalformed)
	}
	if !bytes.Equal(inner.PublicKey.RightAlign(), key.PublicKey().Bytes()) {
		return PrivateKey{}, fmt.Errorf("%w: embedded public key does not match", ErrMalformed)
	}
	return PrivateKey{key, kem}, nil
}

// HPKEContext binds an HPKE envelope to its purpose; the zero value is rejected.
type HPKEContext struct{ value string }

func (c HPKEContext) String() string { return c.value }

func DeviceContext(userID, deviceID ID, vaultVersion uint64) HPKEContext {
	if vaultVersion == 0 {
		return HPKEContext{}
	}
	return HPKEContext{fmt.Sprintf("pavilion/v1/device|%s|%s|%d", userID, deviceID, vaultVersion)}
}

func ShareContext(shareID, ownerID, recipientID ID) HPKEContext {
	return HPKEContext{fmt.Sprintf("pavilion/v1/share|%s|%s|%s", shareID, ownerID, recipientID)}
}

// SealKeyTo seals secret to recipient, authenticated by the sender's account key.
func SealKeyTo(recipient PublicKey, sender PrivateKey, ctx HPKEContext, secret Key) ([]byte, error) {
	if ctx.value == "" || recipient.key == nil || sender.key == nil {
		return nil, fmt.Errorf("%w: missing context or key", ErrInvalidArgument)
	}
	scheme := hpke.KEM_P256_HKDF_SHA256.Scheme()
	pkR, err := scheme.UnmarshalBinaryPublicKey(recipient.key.Bytes())
	if err != nil {
		return nil, err
	}
	skS, err := scheme.UnmarshalBinaryPrivateKey(sender.key.Bytes())
	if err != nil {
		return nil, err
	}
	s, err := hpkeSuite.NewSender(pkR, []byte(ctx.value))
	if err != nil {
		return nil, err
	}
	// The ML-KEM secret is the HPKE pre-shared key, so opening requires breaking both P-256 and ML-KEM.
	psk, kemCiphertext := recipient.kem.Encapsulate()
	enc, sealer, err := s.SetupAuthPSK(rand.Reader, skS, psk, []byte(pskID))
	if err != nil {
		return nil, err
	}
	ciphertext, err := sealer.Seal(secret[:], []byte(ctx.value))
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, hpkeEnvelopeSize)
	out = append(out, envelopeVersion, algorithmHPKE)
	out = append(out, kemCiphertext...)
	out = append(out, enc...)
	return append(out, ciphertext...), nil
}

func OpenKeyFrom(recipient PrivateKey, sender PublicKey, ctx HPKEContext, envelope []byte) (Key, error) {
	if ctx.value == "" || recipient.key == nil || sender.key == nil {
		return Key{}, fmt.Errorf("%w: missing context or key", ErrInvalidArgument)
	}
	if err := checkHeader(envelope, algorithmHPKE); err != nil {
		return Key{}, err
	}
	if len(envelope) != hpkeEnvelopeSize {
		return Key{}, fmt.Errorf("%w: HPKE envelope length", ErrMalformed)
	}
	scheme := hpke.KEM_P256_HKDF_SHA256.Scheme()
	skR, err := scheme.UnmarshalBinaryPrivateKey(recipient.key.Bytes())
	if err != nil {
		return Key{}, err
	}
	pkS, err := scheme.UnmarshalBinaryPublicKey(sender.key.Bytes())
	if err != nil {
		return Key{}, err
	}
	r, err := hpkeSuite.NewReceiver(skR, []byte(ctx.value))
	if err != nil {
		return Key{}, err
	}
	kemCiphertext, rest := envelope[2:2+mlkem.CiphertextSize1024], envelope[2+mlkem.CiphertextSize1024:]
	psk, err := recipient.kem.Decapsulate(kemCiphertext)
	if err != nil {
		return Key{}, ErrDecrypt
	}
	enc, ciphertext := rest[:pointSize], rest[pointSize:]
	opener, err := r.SetupAuthPSK(enc, psk, []byte(pskID), pkS)
	if err != nil {
		return Key{}, ErrDecrypt
	}
	plaintext, err := opener.Open(ciphertext, []byte(ctx.value))
	if err != nil {
		return Key{}, ErrDecrypt
	}
	return KeyFromBytes(plaintext)
}
