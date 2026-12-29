package crypto

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"

	"github.com/cloudflare/circl/hpke"
)

const (
	PublicKeySize    = 65
	hpkeEnvelopeSize = 2 + PublicKeySize + KeySize + 16
)

var hpkeSuite = hpke.NewSuite(hpke.KEM_P256_HKDF_SHA256, hpke.KDF_HKDF_SHA256, hpke.AEAD_AES256GCM)

// PublicKey is a validated P-256 public key; the zero value is not usable.
type PublicKey struct{ key *ecdh.PublicKey }

func ParsePublicKey(b []byte) (PublicKey, error) {
	if len(b) != PublicKeySize {
		return PublicKey{}, fmt.Errorf("%w: public key must be %d bytes", ErrMalformed, PublicKeySize)
	}
	k, err := ecdh.P256().NewPublicKey(b)
	if err != nil {
		return PublicKey{}, fmt.Errorf("%w: public key", ErrMalformed)
	}
	return PublicKey{k}, nil
}

func (p PublicKey) Bytes() []byte { return p.key.Bytes() }

func (p PublicKey) Equal(other PublicKey) bool {
	return p.key != nil && other.key != nil && p.key.Equal(other.key)
}

// PrivateKey is a P-256 private key; it formats as a redacted string.
type PrivateKey struct{ key *ecdh.PrivateKey }

func (PrivateKey) String() string   { return "[redacted]" }
func (PrivateKey) GoString() string { return "[redacted]" }

func NewPrivateKey() (PrivateKey, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return PrivateKey{}, err
	}
	return PrivateKey{k}, nil
}

func PrivateKeyFromScalar(b []byte) (PrivateKey, error) {
	k, err := ecdh.P256().NewPrivateKey(b)
	if err != nil {
		return PrivateKey{}, fmt.Errorf("%w: private key", ErrMalformed)
	}
	return PrivateKey{k}, nil
}

func (k PrivateKey) Scalar() []byte    { return k.key.Bytes() }
func (k PrivateKey) Public() PublicKey { return PublicKey{k.key.PublicKey()} }

func (k PrivateKey) PKCS8() ([]byte, error) { return x509.MarshalPKCS8PrivateKey(k.key) }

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

// ParsePKCS8 rejects keys whose embedded public key is missing or does not match.
func ParsePKCS8(der []byte) (PrivateKey, error) {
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
	embedded, err := ParsePublicKey(inner.PublicKey.RightAlign())
	if err != nil || !embedded.key.Equal(key.PublicKey()) {
		return PrivateKey{}, fmt.Errorf("%w: embedded public key does not match", ErrMalformed)
	}
	return PrivateKey{key}, nil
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
	pkR, err := scheme.UnmarshalBinaryPublicKey(recipient.Bytes())
	if err != nil {
		return nil, err
	}
	skS, err := scheme.UnmarshalBinaryPrivateKey(sender.Scalar())
	if err != nil {
		return nil, err
	}
	s, err := hpkeSuite.NewSender(pkR, []byte(ctx.value))
	if err != nil {
		return nil, err
	}
	enc, sealer, err := s.SetupAuth(rand.Reader, skS)
	if err != nil {
		return nil, err
	}
	ciphertext, err := sealer.Seal(secret[:], []byte(ctx.value))
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, hpkeEnvelopeSize)
	out = append(out, envelopeVersion, algorithmHPKE)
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
	skR, err := scheme.UnmarshalBinaryPrivateKey(recipient.Scalar())
	if err != nil {
		return Key{}, err
	}
	pkS, err := scheme.UnmarshalBinaryPublicKey(sender.Bytes())
	if err != nil {
		return Key{}, err
	}
	r, err := hpkeSuite.NewReceiver(skR, []byte(ctx.value))
	if err != nil {
		return Key{}, err
	}
	enc, ciphertext := envelope[2:2+PublicKeySize], envelope[2+PublicKeySize:]
	opener, err := r.SetupAuth(enc, pkS)
	if err != nil {
		return Key{}, ErrDecrypt
	}
	plaintext, err := opener.Open(ciphertext, []byte(ctx.value))
	if err != nil {
		return Key{}, ErrDecrypt
	}
	return KeyFromBytes(plaintext)
}
