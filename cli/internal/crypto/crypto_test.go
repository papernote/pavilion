package crypto

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got error %v, want %v", got, want)
	}
}

func TestSecretsAreRedacted(t *testing.T) {
	values := []any{Key(fake("k", 32)), RecoveryKey(fake("r", 20)), fakeKeyPair("account")}
	for _, v := range values {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%x"} {
			got := fmt.Sprintf(format, v)
			if got != "[redacted]" && got != fmt.Sprintf("%x", "[redacted]") {
				t.Errorf("%T with %s printed %q", v, format, got)
			}
		}
	}
}

func TestIDsAndBase64(t *testing.T) {
	id := NewID()
	if must(ParseID(id.String())) != id {
		t.Fatal("ID does not round-trip")
	}
	for _, s := range []string{"", "00", strings.Repeat("A", 32), strings.Repeat("g", 32), strings.Repeat("0", 33)} {
		_, err := ParseID(s)
		wantError(t, err, ErrMalformed)
	}
	for _, s := range []string{"AA==", "A", "AB", "+/8", "AA\nAA", "AA A"} {
		_, err := DecodeBase64(s)
		wantError(t, err, ErrMalformed)
	}
	_, err := KeyFromBytes(make([]byte, 31))
	wantError(t, err, ErrMalformed)
}

func TestPasswordRules(t *testing.T) {
	invalid := "surrogate \xed\xa0\x80 bytes"
	_, err := DeriveMaster(invalid, make([]byte, 16), DefaultPasswordParams())
	wantError(t, err, ErrInvalidArgument)
	wantError(t, CheckNewPassword(invalid), ErrInvalidArgument)
	wantError(t, CheckNewPassword(strings.Repeat("ż", 11)), ErrInvalidArgument)
	// NFKC would expand this ligature to three characters, but the rule counts before normalization.
	wantError(t, CheckNewPassword(strings.Repeat("\ufb03", 11)), ErrInvalidArgument)
	for _, ok := range []string{strings.Repeat("ż", 12), strings.Repeat("\U0001F600", 12)} {
		if err := CheckNewPassword(ok); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRecoveryKeyWhitespace(t *testing.T) {
	key := RecoveryKey(fake("r", 20))
	if must(ParseRecoveryKey("\t"+strings.ReplaceAll(key.Display(), "-", "\v\f - ")+"\r\n")) != key {
		t.Fatal("whitespace is not removed")
	}
	_, err := ParseRecoveryKey("\u00a0" + key.Display())
	wantError(t, err, ErrMalformed)
}

func TestZeroContextsAreRejected(t *testing.T) {
	key, account := NewKey(), fakeKeyPair("account")
	for _, ctx := range []Context{{}, VaultKeyPasswordContext(NewID(), 0), VaultKeyRecoveryContext(NewID(), 0)} {
		_, err := Seal(key, ctx, nil)
		wantError(t, err, ErrInvalidArgument)
		_, err = Open(key, ctx, make([]byte, 40))
		wantError(t, err, ErrInvalidArgument)
	}
	ctx := DeviceContext(NewID(), NewID(), 0)
	_, err := SealKeyTo(account.Public(), account, ctx, key)
	wantError(t, err, ErrInvalidArgument)
	_, err = OpenKeyFrom(account, account.Public(), ctx, make([]byte, hpkeEnvelopeSize))
	wantError(t, err, ErrInvalidArgument)
	_, err = SealKeyTo(PublicKey{}, account, DeviceContext(NewID(), NewID(), 1), key)
	wantError(t, err, ErrInvalidArgument)
}

func TestSealingIsRandomized(t *testing.T) {
	key, ctx, account := NewKey(), AccountKeyContext(NewID()), fakeKeyPair("account")
	if bytes.Equal(must(SealKey(key, ctx, key)), must(SealKey(key, ctx, key))) {
		t.Fatal("two symmetric envelopes are equal")
	}
	share := ShareContext(NewID(), NewID(), NewID())
	if bytes.Equal(must(SealKeyTo(account.Public(), account, share, key)), must(SealKeyTo(account.Public(), account, share, key))) {
		t.Fatal("two HPKE envelopes are equal")
	}
	a := must(EncryptChunk(key, ID{}, 0, MinChunkSize, []byte("a")))
	b := must(EncryptChunk(key, ID{}, 0, MinChunkSize, []byte("a")))
	if bytes.Equal(a[:12], b[:12]) {
		t.Fatal("a chunk nonce was reused")
	}
}

func TestOpenKeyRequiresAKey(t *testing.T) {
	key, ctx := NewKey(), AccountKeyContext(NewID())
	_, err := OpenKey(key, ctx, must(Seal(key, ctx, make([]byte, 31))))
	wantError(t, err, ErrMalformed)
	if got := must(OpenKey(key, ctx, must(SealKey(key, ctx, key)))); got != key {
		t.Fatal("key does not round-trip")
	}
}

func TestEveryEnvelopeBitIsAuthenticated(t *testing.T) {
	key, ctx := NewKey(), AccountKeyContext(NewID())
	account, share := fakeKeyPair("account"), ShareContext(NewID(), NewID(), NewID())
	symmetric := must(SealKey(key, ctx, key))
	for i := range symmetric {
		if _, err := Open(key, ctx, withByte(symmetric, i, symmetric[i]^0x80)); err == nil {
			t.Fatalf("symmetric byte %d is not authenticated", i)
		}
	}
	sealed := must(SealKeyTo(account.Public(), account, share, key))
	for i := range sealed {
		if _, err := OpenKeyFrom(account, account.Public(), share, withByte(sealed, i, sealed[i]^0x80)); err == nil {
			t.Fatalf("HPKE byte %d is not authenticated", i)
		}
	}
}

func TestKeyParsing(t *testing.T) {
	account := fakeKeyPair("account")
	public := account.Public().Bytes()
	point, kem := public[:pointSize], public[pointSize:]
	compressed := append([]byte{2 + point[64]&1}, point[1:33]...)
	offCurve := withByte(public, 64, public[64]^1)
	// Both bytes together make the first coefficient larger than the modulus.
	unreduced := withByte(withByte(public, pointSize, 0xff), pointSize+1, 0xff)
	for _, b := range [][]byte{nil, point, append(slices.Clone(compressed), kem...), make([]byte, PublicKeySize), offCurve, unreduced, {0}} {
		_, err := ParsePublicKey(b)
		wantError(t, err, ErrMalformed)
	}
	for _, public := range [][]byte{compressed, {}, make([]byte, pointSize)} {
		_, err := ParsePrivateKey(privateKeyWith(account, public))
		wantError(t, err, ErrMalformed)
	}
	private := must(account.Marshal())
	for _, b := range [][]byte{nil, private[:63], private[:64], private[64:], append(slices.Clone(private), 0)} {
		_, err := ParsePrivateKey(b)
		wantError(t, err, ErrMalformed)
	}
	if !must(ParsePrivateKey(private)).Public().Equal(account.Public()) {
		t.Fatal("private key does not round-trip")
	}
	if account.Public().Equal(PublicKey{account.Public().key, fakeKeyPair("device").Public().kem}) {
		t.Fatal("keys with different ML-KEM halves compare equal")
	}
	if (PublicKey{}).Equal(PublicKey{}) {
		t.Fatal("zero public keys compare equal")
	}
}

func TestMetadataRewrite(t *testing.T) {
	in := `{"v":1,"name":"\ud800","color":"\ud800","size":5,"n":1.50,"N":[ 1 ]}`
	m := must(DecodeMetadata([]byte(in)))
	size := int64(6)
	m.Size = &size
	out := string(must(m.Encode()))
	for _, want := range []string{`"name":"�"`, `"color":"\ud800"`, `"size":6`, `"n":1.50`, `"N":[ 1 ]`} {
		if !strings.Contains(out, want) {
			t.Errorf("%s is missing in %s", want, out)
		}
	}
	if len(out)%256 != 0 {
		t.Errorf("length %d is not padded", len(out))
	}
	m.Size, m.Name = nil, "<new>"
	out = string(must(m.Encode()))
	if strings.Contains(out, `"size"`) || !strings.Contains(out, `"name":"<new>"`) {
		t.Errorf("unexpected metadata %s", out)
	}
	for _, in := range []string{`null`, `{"v":1,"name":"a","size":null}`, `{"v":1,"name":"a","size":-1}`, `{"v":1,"name":"a","size":1.5}`, `{"v":"1","name":"a"}`, `{"v":1,"name":"a"} {}`} {
		_, err := DecodeMetadata([]byte(in))
		wantError(t, err, ErrMalformed)
	}
	for _, name := range []string{"", "\xff", strings.Repeat("a", 256)} {
		_, err := NewFolderMetadata(name).Encode()
		wantError(t, err, ErrInvalidArgument)
	}
}

func TestChunkLimits(t *testing.T) {
	for _, size := range []uint32{0, 1, 32768, 65535, 65537, 98304, 33554432, 1<<32 - 1} {
		_, err := ChunkCount(1, size)
		wantError(t, err, ErrInvalidArgument)
		_, err = EncryptChunk(NewKey(), ID{}, 0, size, []byte("a"))
		wantError(t, err, ErrInvalidArgument)
	}
	for size := uint32(MinChunkSize); size <= MaxChunkSize; size *= 2 {
		if got := must(ChunkCount(uint64(size)*MaxChunks, size)); got != MaxChunks {
			t.Fatalf("got %d chunks", got)
		}
		_, err := ChunkCount(uint64(size)*MaxChunks+1, size)
		wantError(t, err, ErrInvalidArgument)
	}
	key := NewKey()
	_, err := EncryptChunk(key, ID{}, MaxChunks, MinChunkSize, []byte("a"))
	wantError(t, err, ErrInvalidArgument)
	_, err = EncryptChunk(key, ID{}, 0, MinChunkSize, nil)
	wantError(t, err, ErrInvalidArgument)
	_, err = EncryptChunk(key, ID{}, 0, MinChunkSize, make([]byte, MinChunkSize+1))
	wantError(t, err, ErrInvalidArgument)
	_, err = NewManifest(1, MinChunkSize, nil)
	wantError(t, err, ErrInvalidArgument)
	_, err = SealManifest(key, ID{}, Manifest{ChunkSize: MinChunkSize, ChunkCount: 1})
	wantError(t, err, ErrInvalidArgument)
	_, err = DecryptChunk(key, ID{}, must(NewManifest(0, MinChunkSize, nil)), 0, make([]byte, 29))
	wantError(t, err, ErrInvalidArgument)
}

func TestStreams(t *testing.T) {
	key, id := NewKey(), NewID()
	plaintext := patternBytes(2*MinChunkSize + 5)
	var records [][]byte
	m, err := EncryptStream(key, id, MinChunkSize, iotest.HalfReader(bytes.NewReader(plaintext)), func(_ uint32, r []byte) error {
		records = append(records, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(i uint32) ([]byte, error) { return records[i], nil }
	var out bytes.Buffer
	if err := DecryptStream(key, id, m, fetch, &out); err != nil || !bytes.Equal(out.Bytes(), plaintext) {
		t.Fatalf("stream does not round-trip: %v", err)
	}

	boom := errors.New("boom")
	_, err = EncryptStream(key, id, MinChunkSize, iotest.ErrReader(boom), func(uint32, []byte) error { return nil })
	wantError(t, err, boom)
	_, err = EncryptStream(key, id, MinChunkSize, bytes.NewReader(plaintext), func(uint32, []byte) error { return boom })
	wantError(t, err, boom)
	wantError(t, DecryptStream(key, id, m, func(uint32) ([]byte, error) { return nil, boom }, io.Discard), boom)
	wantError(t, DecryptStream(key, id, m, func(uint32) ([]byte, error) { return nil, io.EOF }, io.Discard), ErrMissingChunk)
	dropped := fmt.Errorf("dropped connection: %w", io.EOF)
	if err := DecryptStream(key, id, m, func(uint32) ([]byte, error) { return nil, dropped }, io.Discard); !errors.Is(err, dropped) || errors.Is(err, ErrMissingChunk) {
		t.Fatalf("a dropped connection became %v", err)
	}
	r, w := io.Pipe()
	r.CloseWithError(boom)
	wantError(t, DecryptStream(key, id, m, fetch, w), boom)
	m.Root[0] ^= 1
	wantError(t, DecryptStream(key, id, m, fetch, io.Discard), ErrRootMismatch)
}

func FuzzEnvelope(f *testing.F) {
	key, ctx := Key(fake("k", 32)), AccountKeyContext(fakeID("user"))
	account, share := fakeKeyPair("account"), ShareContext(ID{}, ID{}, ID{})
	f.Add(envelopeFixed(key[:], make([]byte, 12), []byte(ctx.String()), []byte("text")))
	f.Add(hpkeFixed(account.Public(), account, share.String(), make([]byte, 32), key[:]))
	f.Add([]byte{})
	f.Add([]byte{2, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		plaintext, err := Open(key, ctx, b)
		if err == nil && len(b) != len(plaintext)+envelopeOverhead {
			t.Fatal("unexpected plaintext length")
		}
		OpenKeyFrom(account, account.Public(), share, b)
		if len(b) > 0 && b[0] != 1 && err != nil && len(b) > 1 {
			wantError(t, err, ErrUnsupportedVersion)
		}
	})
}

func FuzzManifest(f *testing.F) {
	f.Add(must(NewManifest(0, MinChunkSize, nil)).encode())
	f.Add(must(NewManifest(MinChunkSize+1, MinChunkSize, make([]Hash, 2))).encode())
	f.Add([]byte("PVM1"))
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := decodeManifest(b)
		if err != nil {
			return
		}
		if !bytes.Equal(m.encode(), b) {
			t.Fatal("manifest does not round-trip")
		}
		var total uint64
		if m.ChunkCount > 0 {
			last := m.RecordSize(m.ChunkCount - 1)
			if last <= RecordOverhead || last > uint64(m.ChunkSize)+RecordOverhead {
				t.Fatalf("last record size %d", last)
			}
			total = uint64(m.ChunkCount-1)*uint64(m.ChunkSize) + last - RecordOverhead
		}
		if total != m.PlaintextSize {
			t.Fatal("record sizes do not add up")
		}
	})
}

func FuzzMetadata(f *testing.F) {
	f.Add([]byte(`{"v":1,"name":"a","mime":"b","size":1,"modified":2,"description":"c","x":{"y":1}}`))
	f.Add([]byte(`{"v":1,"Name":"a","name":"\ud800\u0000<","name":"b"}   `))
	f.Add([]byte(`{"v":2}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := DecodeMetadata(b)
		if err != nil {
			return
		}
		once, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		again, err := DecodeMetadata(once)
		if err != nil {
			t.Fatal(err)
		}
		if again.Name != m.Name || len(again.raw) != len(m.raw) || !bytes.Equal(must(again.Encode()), once) {
			t.Fatalf("metadata is not stable: %q", once)
		}
	})
}

func FuzzRecoveryKey(f *testing.F) {
	f.Add(RecoveryKey(fake("r", 20)).Display())
	f.Add("aaaa aaaa-aaaaaaaaaaaaaaaaaaaaaaaa")
	f.Add("ı\n=")
	f.Add("\t" + RecoveryKey(fake("r", 20)).Display() + "\r\n")
	f.Fuzz(func(t *testing.T, s string) {
		k, err := ParseRecoveryKey(s)
		if err != nil {
			return
		}
		if must(ParseRecoveryKey(k.Display())) != k {
			t.Fatal("recovery key does not round-trip")
		}
		if strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\t", "", "\n", "", "\v", "", "\f", "", "\r", "").Replace(s)) != strings.ReplaceAll(k.Display(), "-", "") {
			t.Fatal("non-canonical recovery key accepted")
		}
	})
}
