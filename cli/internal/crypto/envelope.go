package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"fmt"
)

const (
	envelopeVersion  = 0x01
	algorithmAESGCM  = 0x01
	algorithmHPKE    = 0x03
	envelopeOverhead = 2 + sealOverhead
	sealOverhead     = 12 + 16
)

// Context binds a symmetric envelope to its purpose; the zero value is rejected.
type Context struct{ value string }

func (c Context) String() string { return c.value }

func VaultKeyPasswordContext(userID ID, vaultVersion uint64) Context {
	return versionedContext("password", userID, vaultVersion)
}

func VaultKeyRecoveryContext(userID ID, vaultVersion uint64) Context {
	return versionedContext("recovery", userID, vaultVersion)
}

func versionedContext(kind string, userID ID, vaultVersion uint64) Context {
	if vaultVersion == 0 {
		return Context{}
	}
	return Context{fmt.Sprintf("pavilion/v1/vault-key/%s|%s|%d", kind, userID, vaultVersion)}
}

func AccountKeyContext(userID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/account-key|%s", userID)}
}

func NodeKeyContext(userID, nodeID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/node-key|%s|%s", userID, nodeID)}
}

func MetadataContext(nodeID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/node-meta|%s", nodeID)}
}

func ContentKeyContext(nodeID, contentID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/content-key|%s|%s", nodeID, contentID)}
}

// LinkContext is for the key of a share, sealed under the secret of its link.
func LinkContext(shareID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/link|%s", shareID)}
}

// LinkPasswordContext is for the key of a share whose link also needs a password.
func LinkPasswordContext(shareID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/link-password|%s", shareID)}
}

// ShareOwnerContext is for the copy of a share key that lets its owner add items later.
func ShareOwnerContext(userID, shareID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/share-owner|%s|%s", userID, shareID)}
}

// ShareItemContext is for a node key, sealed under the key of a share.
func ShareItemContext(shareID, nodeID ID) Context {
	return Context{fmt.Sprintf("pavilion/v1/share-item|%s|%s", shareID, nodeID)}
}

func Seal(key Key, ctx Context, plaintext []byte) ([]byte, error) {
	if ctx.value == "" {
		return nil, fmt.Errorf("%w: empty context", ErrInvalidArgument)
	}
	return sealEnvelope(key, []byte(ctx.value), plaintext), nil
}

func Open(key Key, ctx Context, envelope []byte) ([]byte, error) {
	if ctx.value == "" {
		return nil, fmt.Errorf("%w: empty context", ErrInvalidArgument)
	}
	return openEnvelope(key, []byte(ctx.value), envelope)
}

func SealKey(key Key, ctx Context, secret Key) ([]byte, error) {
	return Seal(key, ctx, secret[:])
}

func OpenKey(key Key, ctx Context, envelope []byte) (Key, error) {
	b, err := Open(key, ctx, envelope)
	if err != nil {
		return Key{}, err
	}
	return KeyFromBytes(b)
}

func checkHeader(envelope []byte, algorithm byte) error {
	if len(envelope) < 2 {
		return fmt.Errorf("%w: envelope too short", ErrMalformed)
	}
	if envelope[0] != envelopeVersion {
		return fmt.Errorf("%w: envelope version %d", ErrUnsupportedVersion, envelope[0])
	}
	if envelope[1] != algorithm {
		return fmt.Errorf("%w: envelope algorithm %d", ErrUnsupportedAlgorithm, envelope[1])
	}
	return nil
}

func sealEnvelope(key Key, aad, plaintext []byte) []byte {
	out := make([]byte, 0, envelopeOverhead+len(plaintext))
	out = append(out, envelopeVersion, algorithmAESGCM)
	return newAEAD(key).Seal(out, nil, plaintext, aad)
}

func openEnvelope(key Key, aad, envelope []byte) ([]byte, error) {
	if err := checkHeader(envelope, algorithmAESGCM); err != nil {
		return nil, err
	}
	if len(envelope) < envelopeOverhead {
		return nil, fmt.Errorf("%w: envelope too short", ErrMalformed)
	}
	return openSealed(key, aad, envelope[2:])
}

func openSealed(key Key, aad, sealed []byte) ([]byte, error) {
	plaintext, err := newAEAD(key).Open(nil, nil, sealed, aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plaintext, nil
}

// newAEAD generates and prepends its own random nonce, so callers never handle one.
func newAEAD(key Key) cipher.AEAD {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return aead
}
