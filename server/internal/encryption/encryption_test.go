package encryption

import (
	"crypto/ecdh"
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
	check(t, "private key", ValidPrivateKey(envelope(1, 30+138)), true)
	check(t, "too large private key", ValidPrivateKey(envelope(1, 30+513)), false)
}

func TestPoints(t *testing.T) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point := key.PublicKey().Bytes()
	check(t, "point", ValidPublicKey(point), true)
	check(t, "short point", ValidPublicKey(point[:64]), false)
	check(t, "zero", ValidPublicKey(make([]byte, 65)), false)

	sealed := slices.Concat([]byte{1, 2}, point, make([]byte, 48))
	check(t, "hpke", ValidHPKE(sealed), true)
	check(t, "short hpke", ValidHPKE(sealed[:114]), false)
	check(t, "hpke algorithm", ValidHPKE(envelope(1, 115)), false)

	off := slices.Clone(point)
	off[64] ^= 1
	check(t, "off curve", ValidPublicKey(off), false)
	check(t, "hpke off curve", ValidHPKE(slices.Concat([]byte{1, 2}, off, make([]byte, 48))), false)
}
