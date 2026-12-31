package encryption

import (
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"slices"
	"testing"
)

func envelope(alg byte, n int) []byte {
	b := make([]byte, n)
	b[0], b[1] = 1, alg
	return b
}

func check(t *testing.T, name string, err error, valid bool) {
	t.Helper()
	if (err == nil) != valid {
		t.Errorf("%s: %v", name, err)
	}
}

func TestSymmetric(t *testing.T) {
	check(t, "exact", ValidSymmetric(envelope(1, 62), 32), true)
	check(t, "short", ValidSymmetric(envelope(1, 61), 32), false)
	check(t, "long", ValidSymmetric(envelope(1, 63), 32), false)
	check(t, "algorithm", ValidSymmetric(envelope(2, 62), 32), false)
	wrong := envelope(1, 62)
	wrong[0] = 2
	check(t, "version", ValidSymmetric(wrong, 32), false)
	check(t, "empty", ValidSymmetric(nil, 32), false)

	check(t, "empty metadata", ValidMetadata(envelope(1, 30)), false)
	check(t, "largest metadata", ValidMetadata(envelope(1, 64<<10)), true)
	check(t, "too large metadata", ValidMetadata(envelope(1, 64<<10+1)), false)
	check(t, "private key", ValidPrivateKey(envelope(1, 30+64+138)), true)
	check(t, "too large private key", ValidPrivateKey(envelope(1, 30+513)), false)
}

func TestPublicKeys(t *testing.T) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point := key.PublicKey().Bytes()
	private, err := mlkem.GenerateKey1024()
	if err != nil {
		t.Fatal(err)
	}
	kem := private.EncapsulationKey().Bytes()
	public := slices.Concat(point, kem)
	check(t, "public key", ValidPublicKey(public), true)
	check(t, "point without ML-KEM key", ValidPublicKey(point), false)
	check(t, "short public key", ValidPublicKey(public[:len(public)-1]), false)
	check(t, "zero", ValidPublicKey(make([]byte, PublicKeyLen)), false)
	check(t, "unreduced ML-KEM key", ValidPublicKey(slices.Concat(point, []byte{0xff, 0xff}, kem[2:])), false)

	hpke := func(alg byte, point []byte) []byte {
		return slices.Concat([]byte{1, alg}, make([]byte, mlkem.CiphertextSize1024), point, make([]byte, 48))
	}
	sealed := hpke(3, point)
	check(t, "hpke", ValidHPKE(sealed), true)
	check(t, "short hpke", ValidHPKE(sealed[:len(sealed)-1]), false)
	check(t, "hpke algorithm", ValidHPKE(hpke(2, point)), false)

	off := slices.Clone(point)
	off[64] ^= 1
	check(t, "off curve", ValidPublicKey(slices.Concat(off, kem)), false)
	check(t, "hpke off curve", ValidHPKE(hpke(3, off)), false)
}
