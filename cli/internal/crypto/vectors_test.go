package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/mlkem/mlkemtest"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cloudflare/circl/hpke"
)

var update = flag.Bool("update", false, "regenerate protocol/file-format/vectors.json")

var vectorsPath = filepath.Join("..", "..", "..", "protocol", "file-format", "vectors.json")

type b64 []byte

func (b b64) MarshalText() ([]byte, error) { return []byte(EncodeBase64(b)), nil }
func (b *b64) UnmarshalText(text []byte) (err error) {
	*b, err = DecodeBase64(string(text))
	return err
}

type vectorFile struct {
	Format           string             `json:"format"`
	Version          int                `json:"version"`
	Passwords        []passwordVector   `json:"passwords"`
	PasswordParams   []paramsVector     `json:"password_params"`
	RecoveryKeys     []recoveryVector   `json:"recovery_keys"`
	RecoveryInvalid  []textVector       `json:"recovery_keys_invalid"`
	DerivedKeys      []derivedVector    `json:"derived_keys"`
	PrivateKeys      []privateKeyVector `json:"private_keys"`
	Envelopes        []envelopeVector   `json:"envelopes"`
	HPKE             []hpkeVector       `json:"hpke"`
	Metadata         []metadataVector   `json:"metadata"`
	DiskNames        []diskNameVector   `json:"disk_names"`
	Codes            []codeVector       `json:"codes"`
	Contents         []contentVector    `json:"contents"`
	ContentsInvalid  []contentInvalid   `json:"contents_invalid"`
	ManifestsInvalid []manifestInvalid  `json:"manifests_invalid"`
}

type passwordVector struct {
	Name        string `json:"name"`
	Password    string `json:"password"`
	Salt        b64    `json:"salt"`
	Memory      uint32 `json:"m"`
	Time        uint32 `json:"t"`
	Parallelism uint32 `json:"p"`
	Master      b64    `json:"master"`
}

type paramsVector struct {
	Name        string `json:"name"`
	SaltSize    int    `json:"salt_size"`
	Memory      uint32 `json:"m"`
	Time        uint32 `json:"t"`
	Parallelism uint32 `json:"p"`
	Valid       bool   `json:"valid"`
}

type recoveryVector struct {
	Name    string `json:"name"`
	Input   string `json:"input"`
	Key     b64    `json:"key"`
	Display string `json:"display"`
}

type textVector struct {
	Name  string `json:"name"`
	Input string `json:"input"`
}

type derivedVector struct {
	Name   string `json:"name"`
	Input  b64    `json:"input"`
	Info   string `json:"info"`
	Output b64    `json:"output"`
}

type privateKeyVector struct {
	Name      string `json:"name"`
	Private   b64    `json:"private_key"`
	PublicKey b64    `json:"public_key,omitempty"`
	Valid     bool   `json:"valid"`
}

type contextArgs struct {
	Kind         string `json:"kind"`
	UserID       string `json:"user_id,omitempty"`
	DeviceID     string `json:"device_id,omitempty"`
	NodeID       string `json:"node_id,omitempty"`
	ContentID    string `json:"content_id,omitempty"`
	ShareID      string `json:"share_id,omitempty"`
	OwnerID      string `json:"owner_id,omitempty"`
	RecipientID  string `json:"recipient_id,omitempty"`
	VaultVersion uint64 `json:"vault_version,omitempty"`
}

type envelopeVector struct {
	Name        string      `json:"name"`
	Key         b64         `json:"key"`
	ContextArgs contextArgs `json:"context_args"`
	Context     string      `json:"context"`
	Nonce       b64         `json:"nonce,omitempty"`
	Plaintext   b64         `json:"plaintext,omitempty"`
	Envelope    b64         `json:"envelope"`
	Error       string      `json:"error,omitempty"`
}

type hpkeVector struct {
	Name             string      `json:"name"`
	RecipientPrivate b64         `json:"recipient_private"`
	RecipientPublic  b64         `json:"recipient_public"`
	SenderPrivate    b64         `json:"sender_private,omitempty"`
	SenderPublic     b64         `json:"sender_public"`
	ContextArgs      contextArgs `json:"context_args"`
	Context          string      `json:"context"`
	Plaintext        b64         `json:"plaintext,omitempty"`
	Envelope         b64         `json:"envelope"`
	Error            string      `json:"error,omitempty"`
}

type metadataFields struct {
	Name        string  `json:"name"`
	Mime        *string `json:"mime,omitempty"`
	Size        *int64  `json:"size,omitempty"`
	Modified    *int64  `json:"modified,omitempty"`
	Description *string `json:"description,omitempty"`
}

type metadataVector struct {
	Name      string          `json:"name"`
	Plaintext b64             `json:"plaintext"`
	Fields    *metadataFields `json:"fields,omitempty"`
	Unknown   map[string]any  `json:"unknown,omitempty"`
	Error     string          `json:"error,omitempty"`
}

type diskNameVector struct {
	Input string `json:"input"`
	Safe  bool   `json:"safe"`
}

type codeVector struct {
	Kind             string `json:"kind"`
	UserID           string `json:"user_id"`
	AccountPublicKey b64    `json:"account_public_key"`
	Code             string `json:"code"`
}

type recordVector struct {
	Index  uint32 `json:"index"`
	Nonce  b64    `json:"nonce"`
	AAD    b64    `json:"aad"`
	Size   int    `json:"size"`
	SHA256 b64    `json:"sha256"`
	Record b64    `json:"record,omitempty"`
}

type contentVector struct {
	Name            string         `json:"name"`
	ContentID       string         `json:"content_id"`
	ContentKey      b64            `json:"content_key"`
	ChunkSize       uint32         `json:"chunk_size"`
	ChunkCount      uint32         `json:"chunk_count"`
	PlaintextSize   uint64         `json:"plaintext_size"`
	PlaintextSHA256 b64            `json:"plaintext_sha256"`
	Records         []recordVector `json:"records"`
	Root            b64            `json:"root"`
	ManifestNonce   b64            `json:"manifest_nonce"`
	ManifestAAD     b64            `json:"manifest_aad"`
	ManifestPlain   b64            `json:"manifest_plaintext"`
	Manifest        b64            `json:"manifest"`
}

type recordChange struct {
	Position int    `json:"position"`
	Op       string `json:"op"`
	Offset   int    `json:"offset,omitempty"`
	Size     int    `json:"size,omitempty"`
	Nonce    b64    `json:"nonce,omitempty"`
}

type contentInvalid struct {
	Name    string        `json:"name"`
	Content string        `json:"content"`
	Order   []int         `json:"order"`
	Change  *recordChange `json:"change,omitempty"`
	Error   string        `json:"error"`
}

type manifestInvalid struct {
	Name       string `json:"name"`
	ContentID  string `json:"content_id"`
	ContentKey b64    `json:"content_key"`
	ChunkSize  uint32 `json:"api_chunk_size"`
	ChunkCount uint32 `json:"api_chunk_count"`
	Envelope   b64    `json:"envelope"`
	Error      string `json:"error"`
}

var errorNames = map[string]error{
	"unsupported_version":   ErrUnsupportedVersion,
	"unsupported_algorithm": ErrUnsupportedAlgorithm,
	"malformed":             ErrMalformed,
	"decrypt":               ErrDecrypt,
	"manifest_mismatch":     ErrManifestMismatch,
	"missing_chunk":         ErrMissingChunk,
	"root_mismatch":         ErrRootMismatch,
}

func fake(label string, size int) []byte {
	sum := sha256.Sum256([]byte("pavilion fake test value: " + label))
	return sum[:size]
}

func fakeID(label string) ID { return ID(fake("id "+label, 16)) }

func fakeKeyPair(label string) PrivateKey {
	seed := slices.Concat(fake("ml-kem d "+label, 32), fake("ml-kem z "+label, 32))
	return PrivateKey{must(ecdh.P256().NewPrivateKey(fake("scalar "+label, 32))), must(mlkem.NewDecapsulationKey1024(seed))}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func patternBytes(size int) []byte {
	b := make([]byte, size)
	for i := range b {
		b[i] = byte(i*31 + (i>>8)*17 + 7)
	}
	return b
}

func sealFixed(key, nonce, aad, plaintext []byte) []byte {
	gcm := must(cipher.NewGCM(must(aes.NewCipher(key))))
	return gcm.Seal(slices.Clone(nonce), nonce, plaintext, aad)
}

func envelopeFixed(key, nonce, aad, plaintext []byte) []byte {
	return append([]byte{1, 1}, sealFixed(key, nonce, aad, plaintext)...)
}

func hpkeFixed(recipient PublicKey, sender PrivateKey, context string, seed, plaintext []byte) []byte {
	psk, kemCiphertext, err := mlkemtest.Encapsulate1024(recipient.kem, seed)
	if err != nil {
		panic(err)
	}
	scheme := hpke.KEM_P256_HKDF_SHA256.Scheme()
	pkR := must(scheme.UnmarshalBinaryPublicKey(recipient.key.Bytes()))
	skS := must(scheme.UnmarshalBinaryPrivateKey(sender.key.Bytes()))
	s := must(hpkeSuite.NewSender(pkR, []byte(context)))
	enc, sealer, err := s.SetupAuthPSK(bytes.NewReader(seed), skS, psk, []byte(pskID))
	if err != nil {
		panic(err)
	}
	return slices.Concat([]byte{1, 3}, kemCiphertext, enc, must(sealer.Seal(plaintext, []byte(context))))
}

// privateKeyWith marshals k with another embedded P-256 public key, or with none.
func privateKeyWith(k PrivateKey, public []byte) []byte {
	seed, der := k.kem.Bytes(), must(k.Marshal())[mlkem.SeedSize:]
	var outer pkcs8Info
	must(asn1.Unmarshal(der, &outer))
	inner := sec1PrivateKey{Version: 1, PrivateKey: k.key.Bytes()}
	if public != nil {
		inner.PublicKey = asn1.BitString{Bytes: public, BitLength: len(public) * 8}
	}
	outer.PrivateKey = must(asn1.Marshal(inner))
	return append(seed, must(asn1.Marshal(outer))...)
}

func flipLast(b []byte) []byte {
	b = slices.Clone(b)
	b[len(b)-1] ^= 1
	return b
}

func withByte(b []byte, index int, value byte) []byte {
	b = slices.Clone(b)
	b[index] = value
	return b
}

func symmetricContext(a contextArgs) (Context, error) {
	id := func(s string) ID { return must(ParseID(s)) }
	switch a.Kind {
	case "vault-key/password":
		return VaultKeyPasswordContext(id(a.UserID), a.VaultVersion), nil
	case "vault-key/recovery":
		return VaultKeyRecoveryContext(id(a.UserID), a.VaultVersion), nil
	case "account-key":
		return AccountKeyContext(id(a.UserID)), nil
	case "node-key":
		return NodeKeyContext(id(a.UserID), id(a.NodeID)), nil
	case "node-meta":
		return MetadataContext(id(a.NodeID)), nil
	case "content-key":
		return ContentKeyContext(id(a.NodeID), id(a.ContentID)), nil
	case "link":
		return LinkContext(id(a.ShareID)), nil
	case "link-password":
		return LinkPasswordContext(id(a.ShareID)), nil
	case "share-owner":
		return ShareOwnerContext(id(a.UserID), id(a.ShareID)), nil
	case "share-item":
		return ShareItemContext(id(a.ShareID), id(a.NodeID)), nil
	}
	return Context{}, fmt.Errorf("unknown context kind %q", a.Kind)
}

func hpkeContext(a contextArgs) (HPKEContext, error) {
	id := func(s string) ID { return must(ParseID(s)) }
	switch a.Kind {
	case "device":
		return DeviceContext(id(a.UserID), id(a.DeviceID), a.VaultVersion), nil
	case "share":
		return ShareContext(id(a.ShareID), id(a.OwnerID), id(a.RecipientID)), nil
	}
	return HPKEContext{}, fmt.Errorf("unknown HPKE context kind %q", a.Kind)
}

func buildVectors() *vectorFile {
	v := &vectorFile{Format: "pavilion-vectors", Version: 1}
	buildKeyVectors(v)
	buildEnvelopeVectors(v)
	buildMetadataVectors(v)
	buildContentVectors(v)
	return v
}

func buildKeyVectors(v *vectorFile) {
	for _, p := range []passwordVector{
		{Name: "ascii", Password: "fake test password 1", Memory: 65536, Time: 3, Parallelism: 1},
		{Name: "nfkc changes the password", Password: "\ufb01ctional \uff30\uff21\uff33\uff33 e\u0301\u2460", Memory: 65536, Time: 3, Parallelism: 1},
		{Name: "already normalized form of the previous password", Password: "fictional PASS \u00e91", Memory: 65536, Time: 3, Parallelism: 1},
		{Name: "outer spaces are kept", Password: "  spaced password  ", Memory: 65536, Time: 3, Parallelism: 1},
		{Name: "other accepted parameters", Password: "fake test password 1", Memory: 131072, Time: 4, Parallelism: 2},
	} {
		p.Salt = fake("password salt", 16)
		master := must(DeriveMaster(p.Password, p.Salt, PasswordParams{p.Memory, p.Time, p.Parallelism}))
		p.Master = master[:]
		v.Passwords = append(v.Passwords, p)
	}

	v.PasswordParams = []paramsVector{
		{"minimum", 16, 65536, 3, 1, true},
		{"maximum", 16, 262144, 10, 4, true},
		{"memory too low", 16, 65535, 3, 1, false},
		{"memory too high", 16, 262145, 3, 1, false},
		{"time too low", 16, 65536, 2, 1, false},
		{"time too high", 16, 65536, 11, 1, false},
		{"parallelism too low", 16, 65536, 3, 0, false},
		{"parallelism too high", 16, 65536, 3, 5, false},
		{"parallelism 257", 16, 65536, 3, 257, false},
		{"salt too short", 15, 65536, 3, 1, false},
		{"salt too long", 17, 65536, 3, 1, false},
		{"salt empty", 0, 65536, 3, 1, false},
	}

	recovery := RecoveryKey(fake("recovery key", 20))
	display := recovery.Display()
	lower := string(bytes.ToLower([]byte(display)))
	compact := string(bytes.ReplaceAll([]byte(display), []byte("-"), nil))
	v.RecoveryKeys = []recoveryVector{
		{"canonical", display, recovery[:], display},
		{"lowercase", lower, recovery[:], display},
		{"no separators", compact, recovery[:], display},
		{"spaces", " " + string(bytes.ReplaceAll([]byte(lower), []byte("-"), []byte(" - "))) + " ", recovery[:], display},
		{"all zero", "AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA", make([]byte, 20), "AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA"},
	}
	v.RecoveryInvalid = []textVector{
		{"empty", ""},
		{"too short", display[:len(display)-1]},
		{"too long", display + "A"},
		{"digit outside the alphabet", "1" + display[1:]},
		{"padding", display[:len(display)-1] + "="},
		{"symbol", "_" + display[1:]},
	}

	master, vault, link := fake("master", 32), fake("vault key", 32), fake("link secret", 32)
	derived := func(name string, input []byte, info string, output Key) {
		v.DerivedKeys = append(v.DerivedKeys, derivedVector{name, input, info, output[:]})
	}
	derived("auth", master, "pavilion/v1/auth", AuthKey(Key(master)))
	derived("password_wrap", master, "pavilion/v1/password-wrap", PasswordWrapKey(Key(master)))
	derived("recovery_auth", recovery[:], "pavilion/v1/recovery-auth", RecoveryAuth(recovery))
	derived("recovery_wrap", recovery[:], "pavilion/v1/recovery-wrap", RecoveryWrapKey(recovery))
	derived("node_wrap", vault, "pavilion/v1/node-wrap", NodeWrapKey(Key(vault)))
	derived("account_wrap", vault, "pavilion/v1/account-wrap", AccountWrapKey(Key(vault)))
	derived("link_wrap", link, "pavilion/v1/link-wrap", LinkWrapKey(Key(link)))
	both := slices.Concat(link, master)
	derived("link_password_wrap", both, "pavilion/v1/link-password-wrap", LinkPasswordWrapKey(Key(link), Key(master)))
	derived("link_password_proof", both, "pavilion/v1/link-password-proof", LinkPasswordProof(Key(link), Key(master)))
	derived("share_owner_wrap", vault, "pavilion/v1/share-owner-wrap", ShareOwnerWrapKey(Key(vault)))

	account, device := fakeKeyPair("account"), fakeKeyPair("device")
	v.PrivateKeys = []privateKeyVector{
		{"account", must(account.Marshal()), account.Public().Bytes(), true},
		{"device", must(device.Marshal()), device.Public().Bytes(), true},
		{"no embedded public key", privateKeyWith(account, nil), nil, false},
		{"embedded public key of another key", privateKeyWith(account, device.key.PublicKey().Bytes()), nil, false},
		{"truncated", must(account.Marshal())[:100], nil, false},
	}

	v.Codes = []codeVector{{
		Kind: "account", UserID: fakeID("user").String(), AccountPublicKey: account.Public().Bytes(),
		Code: AccountFingerprint(fakeID("user"), account.Public()),
	}}
}

func buildEnvelopeVectors(v *vectorFile) {
	user, node, content := fakeID("user").String(), fakeID("node").String(), fakeID("content").String()
	share, device, recipient := fakeID("share").String(), fakeID("device").String(), fakeID("recipient").String()
	account, deviceKey, recipientKey := fakeKeyPair("account"), fakeKeyPair("device"), fakeKeyPair("recipient")

	seal := func(name, key string, args contextArgs, plaintext []byte) {
		context := must(symmetricContext(args)).String()
		k, nonce := fake(key, 32), fake("nonce "+name, 12)
		v.Envelopes = append(v.Envelopes, envelopeVector{
			Name: name, Key: k, ContextArgs: args, Context: context, Nonce: nonce, Plaintext: plaintext,
			Envelope: envelopeFixed(k, nonce, []byte(context), plaintext),
		})
	}
	vault, nodeKey, contentKey := fake("vault key", 32), fake("node key", 32), fake("content key", 32)
	shareKey := fake("share key", 32)
	seal("vault key by password", "password wrap key", contextArgs{Kind: "vault-key/password", UserID: user, VaultVersion: 1}, vault)
	seal("vault key by password, later version", "password wrap key", contextArgs{Kind: "vault-key/password", UserID: user, VaultVersion: 12}, vault)
	seal("vault key by recovery key", "recovery wrap key", contextArgs{Kind: "vault-key/recovery", UserID: user, VaultVersion: 1}, vault)
	seal("account private key", "account wrap key", contextArgs{Kind: "account-key", UserID: user}, must(account.Marshal()))
	seal("node key", "node wrap key", contextArgs{Kind: "node-key", UserID: user, NodeID: node}, nodeKey)
	seal("metadata", "node key", contextArgs{Kind: "node-meta", NodeID: node},
		must(NewFileMetadata("report.pdf", "application/pdf", 12345, 1767000000000, "").Encode()))
	seal("content key", "node key", contextArgs{Kind: "content-key", NodeID: node, ContentID: content}, contentKey)
	seal("share key by link", "link wrap key", contextArgs{Kind: "link", ShareID: share}, shareKey)
	seal("node key in a share", "share key", contextArgs{Kind: "share-item", ShareID: share, NodeID: node}, nodeKey)

	base := v.Envelopes[0]
	invalid := func(name, err string, change func(*envelopeVector)) {
		e := base
		e.Name, e.Error, e.Plaintext, e.Nonce = name, err, nil, nil
		change(&e)
		e.Context = must(symmetricContext(e.ContextArgs)).String()
		v.Envelopes = append(v.Envelopes, e)
	}
	invalid("wrong key", "decrypt", func(e *envelopeVector) { e.Key = fake("another key", 32) })
	invalid("wrong user", "decrypt", func(e *envelopeVector) { e.ContextArgs.UserID = recipient })
	invalid("wrong vault version", "decrypt", func(e *envelopeVector) { e.ContextArgs.VaultVersion = 2 })
	invalid("wrong purpose", "decrypt", func(e *envelopeVector) { e.ContextArgs.Kind = "vault-key/recovery" })
	invalid("flipped tag", "decrypt", func(e *envelopeVector) { e.Envelope = flipLast(e.Envelope) })
	invalid("flipped nonce", "decrypt", func(e *envelopeVector) { e.Envelope = withByte(e.Envelope, 2, e.Envelope[2]^1) })
	invalid("last byte removed", "decrypt", func(e *envelopeVector) { e.Envelope = e.Envelope[:len(e.Envelope)-1] })
	invalid("shorter than nonce and tag", "malformed", func(e *envelopeVector) { e.Envelope = e.Envelope[:29] })
	invalid("only a header", "malformed", func(e *envelopeVector) { e.Envelope = e.Envelope[:2] })
	invalid("empty", "malformed", func(e *envelopeVector) { e.Envelope = b64{} })
	invalid("unknown version", "unsupported_version", func(e *envelopeVector) { e.Envelope = withByte(e.Envelope, 0, 2) })
	invalid("unknown algorithm", "unsupported_algorithm", func(e *envelopeVector) { e.Envelope = withByte(e.Envelope, 1, 2) })
	invalid("HPKE algorithm", "unsupported_algorithm", func(e *envelopeVector) { e.Envelope = withByte(e.Envelope, 1, 3) })

	seal("share key by link and password", "link password wrap key", contextArgs{Kind: "link-password", ShareID: share}, shareKey)
	base = v.Envelopes[len(v.Envelopes)-1]
	invalid("link with a password read as a normal link", "decrypt", func(e *envelopeVector) { e.ContextArgs.Kind = "link" })
	seal("share key for its owner", "share owner wrap key", contextArgs{Kind: "share-owner", UserID: user, ShareID: share}, shareKey)

	sealHPKE := func(name string, to PrivateKey, args contextArgs, plaintext []byte) {
		context := must(hpkeContext(args)).String()
		v.HPKE = append(v.HPKE, hpkeVector{
			Name: name, RecipientPrivate: must(to.Marshal()), RecipientPublic: to.Public().Bytes(),
			SenderPrivate: must(account.Marshal()), SenderPublic: account.Public().Bytes(),
			ContextArgs: args, Context: context, Plaintext: plaintext,
			Envelope: hpkeFixed(to.Public(), account, context, fake("ephemeral "+name, 32), plaintext),
		})
	}
	sealHPKE("vault key to device", deviceKey, contextArgs{Kind: "device", UserID: user, DeviceID: device, VaultVersion: 1}, vault)
	sealHPKE("share key to recipient", recipientKey, contextArgs{Kind: "share", ShareID: share, OwnerID: user, RecipientID: recipient}, shareKey)

	hpkeBase := v.HPKE[0]
	invalidHPKE := func(name, err string, change func(*hpkeVector)) {
		e := hpkeBase
		e.Name, e.Error, e.Plaintext, e.SenderPrivate = name, err, nil, nil
		change(&e)
		e.Context = must(hpkeContext(e.ContextArgs)).String()
		v.HPKE = append(v.HPKE, e)
	}
	for _, wrong := range []struct {
		name string
		key  PrivateKey
	}{
		{"wrong recipient key", recipientKey},
		{"wrong P-256 half", PrivateKey{recipientKey.key, deviceKey.kem}},
		{"wrong ML-KEM half", PrivateKey{deviceKey.key, recipientKey.kem}},
	} {
		invalidHPKE(wrong.name, "decrypt", func(e *hpkeVector) {
			e.RecipientPrivate, e.RecipientPublic = must(wrong.key.Marshal()), wrong.key.Public().Bytes()
		})
	}
	invalidHPKE("wrong sender key", "decrypt", func(e *hpkeVector) { e.SenderPublic = recipientKey.Public().Bytes() })
	invalidHPKE("wrong device", "decrypt", func(e *hpkeVector) { e.ContextArgs.DeviceID = node })
	invalidHPKE("wrong vault version", "decrypt", func(e *hpkeVector) { e.ContextArgs.VaultVersion = 2 })
	invalidHPKE("flipped tag", "decrypt", func(e *hpkeVector) { e.Envelope = flipLast(e.Envelope) })
	invalidHPKE("encapsulated key not on the curve", "decrypt", func(e *hpkeVector) { e.Envelope = withByte(e.Envelope, 1634, e.Envelope[1634]^1) })
	invalidHPKE("last byte removed", "malformed", func(e *hpkeVector) { e.Envelope = e.Envelope[:len(e.Envelope)-1] })
	invalidHPKE("extra byte", "malformed", func(e *hpkeVector) { e.Envelope = append(slices.Clone(e.Envelope), 0) })
	invalidHPKE("unknown version", "unsupported_version", func(e *hpkeVector) { e.Envelope = withByte(e.Envelope, 0, 2) })
	invalidHPKE("symmetric algorithm", "unsupported_algorithm", func(e *hpkeVector) { e.Envelope = withByte(e.Envelope, 1, 1) })
}

func buildMetadataVectors(v *vectorFile) {
	pad := func(s string) []byte {
		b := []byte(s)
		for len(b)%256 != 0 {
			b = append(b, ' ')
		}
		return b
	}
	valid := func(name string, plaintext []byte, unknown map[string]any) {
		m := must(DecodeMetadata(plaintext))
		v.Metadata = append(v.Metadata, metadataVector{
			Name: name, Plaintext: plaintext, Unknown: unknown,
			Fields: &metadataFields{m.Name, m.Mime, m.Size, m.Modified, m.Description},
		})
	}
	valid("file", pad(`{"v":1,"name":"report.pdf","mime":"application/pdf","size":12345,"modified":1767000000000,"description":""}`), nil)
	valid("folder", pad(`{"v":1,"name":"Photos"}`), nil)
	valid("folder with description", pad(`{"v":1,"name":"Photos","description":"summer"}`), nil)
	valid("unicode name", pad(`{"v":1,"name":"Żółć 日本 🗂.txt","mime":"text/plain","size":0,"modified":0,"description":"a<b>&c"}`), nil)
	exact := `{"v":1,"name":"` + string(bytes.Repeat([]byte("a"), 239)) + `"}`
	valid("exactly 256 bytes, no padding", []byte(exact), nil)
	valid("257 bytes, padded to 512", pad(`{"v":1,"name":"`+string(bytes.Repeat([]byte("a"), 240))+`"}`), nil)
	valid("255 code points outside the BMP", pad(`{"v":1,"name":"`+string(bytes.Repeat([]byte("🗂"), 255))+`"}`), nil)
	valid("unknown fields", pad(`{"v":1,"name":"a","color":"red","nested":{"b":[1,2]}}`), map[string]any{"color": "red", "nested": map[string]any{"b": []any{1, 2}}})
	valid("field names are case-sensitive", pad(`{"v":1,"name":"right","Name":"wrong","SIZE":5}`), map[string]any{"Name": "wrong", "SIZE": 5})

	invalid := func(name, err string, plaintext []byte) {
		v.Metadata = append(v.Metadata, metadataVector{Name: name, Plaintext: plaintext, Error: err})
	}
	invalid("invalid UTF-8", "malformed", pad("{\"v\":1,\"name\":\"a\xff\"}"))
	invalid("not JSON", "malformed", pad(`{"v":1,`))
	invalid("not an object", "malformed", pad(`[1]`))
	invalid("empty name", "malformed", pad(`{"v":1,"name":""}`))
	invalid("256 code points", "malformed", pad(`{"v":1,"name":"`+string(bytes.Repeat([]byte("a"), 256))+`"}`))
	invalid("name missing", "malformed", pad(`{"v":1}`))
	invalid("only a differently cased name", "malformed", pad(`{"v":1,"Name":"a"}`))
	invalid("name is not a string", "malformed", pad(`{"v":1,"name":5}`))
	invalid("version missing", "malformed", pad(`{"name":"a"}`))
	invalid("unknown version", "unsupported_version", pad(`{"v":2,"name":"a"}`))

	v.DiskNames = []diskNameVector{
		{"report.pdf", true}, {"...", true}, {".hidden", true}, {"a..b", true},
		{".", false}, {"..", false}, {"a/b", false}, {"../a", false}, {`a\b`, false}, {"a\x00b", false},
	}
}

func buildContentVectors(v *vectorFile) {
	const chunkSize = 65536
	for _, c := range []struct {
		name string
		size int
	}{
		{"empty", 0}, {"one byte", 1}, {"exactly one chunk", chunkSize},
		{"one chunk and one byte", chunkSize + 1}, {"several chunks", 3*chunkSize + 1000},
	} {
		id, key := fakeID("content "+c.name), fake("content key "+c.name, 32)
		plaintext := patternBytes(c.size)
		sum := sha256.Sum256(plaintext)
		vec := contentVector{
			Name: c.name, ContentID: id.String(), ContentKey: key, ChunkSize: chunkSize,
			PlaintextSize: uint64(c.size), PlaintextSHA256: sum[:], Records: []recordVector{},
		}
		var hashes []byte
		for index := 0; index*chunkSize < c.size; index++ {
			chunk := plaintext[index*chunkSize : min(c.size, (index+1)*chunkSize)]
			aad := slices.Concat([]byte("PVC1\x01"), id[:])
			aad = binary.BigEndian.AppendUint32(aad, uint32(index))
			aad = binary.BigEndian.AppendUint32(aad, chunkSize)
			nonce := fake(fmt.Sprintf("nonce %s %d", c.name, index), 12)
			record := sealFixed(key, nonce, aad, chunk)
			hash := sha256.Sum256(record)
			hashes = append(hashes, hash[:]...)
			r := recordVector{Index: uint32(index), Nonce: nonce, AAD: aad, Size: len(record), SHA256: hash[:]}
			if len(record) <= 2048 {
				r.Record = record
			}
			vec.Records = append(vec.Records, r)
		}
		root := sha256.Sum256(hashes)
		vec.ChunkCount, vec.Root = uint32(len(vec.Records)), root[:]
		vec.ManifestPlain = manifestPlain(chunkSize, vec.ChunkCount, vec.PlaintextSize, root)
		vec.ManifestNonce = fake("manifest nonce "+c.name, 12)
		vec.ManifestAAD = slices.Concat([]byte("PVM1\x01"), id[:])
		vec.Manifest = envelopeFixed(key, vec.ManifestNonce, vec.ManifestAAD, vec.ManifestPlain)
		v.Contents = append(v.Contents, vec)
	}

	const several = "several chunks"
	all := []int{0, 1, 2, 3}
	v.ContentsInvalid = []contentInvalid{
		{"first chunk missing", several, []int{1, 2, 3}, nil, "decrypt"},
		{"middle chunk missing", several, []int{0, 2, 3}, nil, "decrypt"},
		{"last chunk missing", several, []int{0, 1, 2}, nil, "missing_chunk"},
		{"all chunks missing", several, []int{}, nil, "missing_chunk"},
		{"reordered", several, []int{0, 2, 1, 3}, nil, "decrypt"},
		{"duplicated", several, []int{0, 1, 1, 2, 3}, nil, "decrypt"},
		{"replaced by another", several, []int{0, 1, 1, 3}, nil, "decrypt"},
		{"flipped tag", several, all, &recordChange{Position: 1, Op: "flip", Offset: chunkSize + 27}, "decrypt"},
		{"flipped ciphertext", several, all, &recordChange{Position: 0, Op: "flip", Offset: 12}, "decrypt"},
		{"truncated full chunk", several, all, &recordChange{Position: 1, Op: "truncate", Size: 1028}, "malformed"},
		{"truncated last chunk", several, all, &recordChange{Position: 3, Op: "truncate", Size: 1027}, "malformed"},
		{"valid chunk encrypted again", several, all, &recordChange{Position: 2, Op: "reencrypt", Nonce: fake("second nonce", 12)}, "root_mismatch"},
	}

	base := v.Contents[4]
	invalid := func(name, err string, change func(*manifestInvalid)) {
		m := manifestInvalid{
			Name: name, ContentID: base.ContentID, ContentKey: base.ContentKey,
			ChunkSize: base.ChunkSize, ChunkCount: base.ChunkCount, Envelope: base.Manifest, Error: err,
		}
		change(&m)
		v.ManifestsInvalid = append(v.ManifestsInvalid, m)
	}
	resealed := func(name string, plaintext []byte) func(*manifestInvalid) {
		return func(m *manifestInvalid) {
			m.Envelope = envelopeFixed(base.ContentKey, fake("nonce "+name, 12), base.ManifestAAD, plaintext)
		}
	}
	plain := func(name, err string, plaintext []byte) { invalid(name, err, resealed(name, plaintext)) }
	root := Hash(base.Root)
	invalid("API chunk size differs", "manifest_mismatch", func(m *manifestInvalid) { m.ChunkSize *= 2 })
	invalid("API chunk count differs", "manifest_mismatch", func(m *manifestInvalid) { m.ChunkCount-- })
	invalid("wrong content ID", "decrypt", func(m *manifestInvalid) { m.ContentID = fakeID("another content").String() })
	invalid("wrong content key", "decrypt", func(m *manifestInvalid) { m.ContentKey = fake("another key", 32) })
	invalid("flipped tag", "decrypt", func(m *manifestInvalid) { m.Envelope = flipLast(m.Envelope) })
	invalid("unknown envelope version", "unsupported_version", func(m *manifestInvalid) { m.Envelope = withByte(m.Envelope, 0, 2) })
	plain("unknown manifest version", "unsupported_version", withByte(base.ManifestPlain, 4, 2))
	plain("unknown manifest algorithm", "unsupported_algorithm", withByte(base.ManifestPlain, 5, 2))
	plain("wrong magic", "malformed", withByte(base.ManifestPlain, 2, 'C'))
	plain("reserved is not zero", "malformed", withByte(base.ManifestPlain, 7, 1))
	plain("too short", "malformed", base.ManifestPlain[:55])
	plain("too long", "malformed", append(slices.Clone(base.ManifestPlain), 0))
	plain("chunk count too low", "malformed", manifestPlain(chunkSize, 3, base.PlaintextSize, root))
	plain("chunk count too high", "malformed", manifestPlain(chunkSize, 5, base.PlaintextSize, root))
	plain("chunk size too small", "malformed", manifestPlain(32768, 7, base.PlaintextSize, root))
	plain("chunk size too large", "malformed", manifestPlain(33554432, 1, base.PlaintextSize, root))
	plain("chunk size is not a power of two", "malformed", manifestPlain(65537, 4, base.PlaintextSize, root))
	plain("too many chunks", "malformed", manifestPlain(chunkSize, MaxChunks+1, MaxChunks*chunkSize+1, root))
	plain("plaintext size overflow", "malformed", manifestPlain(chunkSize, 0, 1<<64-1, root))
}

func manifestPlain(chunkSize, chunkCount uint32, size uint64, root Hash) []byte {
	b := []byte("PVM1\x01\x01\x00\x00")
	b = binary.BigEndian.AppendUint32(b, chunkSize)
	b = binary.BigEndian.AppendUint32(b, chunkCount)
	b = binary.BigEndian.AppendUint64(b, size)
	return append(b, root[:]...)
}

func (c contentVector) records() [][]byte {
	plaintext := patternBytes(int(c.PlaintextSize))
	var out [][]byte
	for i, r := range c.Records {
		start := i * int(c.ChunkSize)
		chunk := plaintext[start:min(len(plaintext), start+int(c.ChunkSize))]
		out = append(out, sealFixed(c.ContentKey, r.Nonce, r.AAD, chunk))
	}
	return out
}

func loadVectors(t *testing.T) *vectorFile {
	t.Helper()
	data, err := os.ReadFile(vectorsPath)
	if err != nil {
		t.Fatal(err)
	}
	var v vectorFile
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return &v
}

func checkError(t *testing.T, got error, want string) {
	t.Helper()
	if want == "" {
		if got != nil {
			t.Fatalf("unexpected error: %v", got)
		}
		return
	}
	target, ok := errorNames[want]
	if !ok {
		t.Fatalf("unknown error name %q", want)
	}
	if !errors.Is(got, target) {
		t.Fatalf("got error %v, want %v", got, target)
	}
}

func equal(t *testing.T, what string, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("%s: got %x, want %x", what, got, want)
	}
}

func TestVectorsAreCurrent(t *testing.T) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(buildVectors()); err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(vectorsPath, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	committed, err := os.ReadFile(vectorsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), committed) {
		t.Fatal("vectors.json differs from the generator output")
	}
}

func TestVectorPasswords(t *testing.T) {
	v := loadVectors(t)
	for _, p := range v.Passwords {
		master, err := DeriveMaster(p.Password, p.Salt, PasswordParams{p.Memory, p.Time, p.Parallelism})
		checkError(t, err, "")
		equal(t, p.Name, master[:], p.Master)
	}
	for _, p := range v.PasswordParams {
		params := PasswordParams{p.Memory, p.Time, p.Parallelism}
		if p.Valid {
			checkError(t, params.Validate(), "")
			continue
		}
		if _, err := DeriveMaster("fake test password 1", make([]byte, p.SaltSize), params); !errors.Is(err, ErrPasswordParams) {
			t.Fatalf("%s: got %v", p.Name, err)
		}
	}
}

func TestVectorKeys(t *testing.T) {
	v := loadVectors(t)
	for _, r := range v.RecoveryKeys {
		k, err := ParseRecoveryKey(r.Input)
		checkError(t, err, "")
		equal(t, r.Name, k[:], r.Key)
		if k.Display() != r.Display {
			t.Fatalf("%s: display %q", r.Name, k.Display())
		}
	}
	for _, r := range v.RecoveryInvalid {
		if _, err := ParseRecoveryKey(r.Input); !errors.Is(err, ErrMalformed) {
			t.Fatalf("%s: got %v", r.Name, err)
		}
	}
	for _, d := range v.DerivedKeys {
		var got Key
		switch d.Name {
		case "auth":
			got = AuthKey(Key(d.Input))
		case "password_wrap":
			got = PasswordWrapKey(Key(d.Input))
		case "recovery_auth":
			got = RecoveryAuth(RecoveryKey(d.Input))
		case "recovery_wrap":
			got = RecoveryWrapKey(RecoveryKey(d.Input))
		case "node_wrap":
			got = NodeWrapKey(Key(d.Input))
		case "account_wrap":
			got = AccountWrapKey(Key(d.Input))
		case "link_wrap":
			got = LinkWrapKey(Key(d.Input))
		case "link_password_wrap":
			got = LinkPasswordWrapKey(Key(d.Input[:32]), Key(d.Input[32:]))
		case "link_password_proof":
			got = LinkPasswordProof(Key(d.Input[:32]), Key(d.Input[32:]))
		case "share_owner_wrap":
			got = ShareOwnerWrapKey(Key(d.Input))
		default:
			t.Fatalf("unknown derived key %q", d.Name)
		}
		equal(t, d.Name, got[:], d.Output)
	}
	for _, p := range v.PrivateKeys {
		k, err := ParsePrivateKey(p.Private)
		if !p.Valid {
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("%s: got %v", p.Name, err)
			}
			continue
		}
		checkError(t, err, "")
		equal(t, p.Name, k.Public().Bytes(), p.PublicKey)
		equal(t, p.Name, must(k.Marshal()), p.Private)
	}
	for _, c := range v.Codes {
		if got := AccountFingerprint(must(ParseID(c.UserID)), must(ParsePublicKey(c.AccountPublicKey))); got != c.Code {
			t.Fatalf("%s code: got %s, want %s", c.Kind, got, c.Code)
		}
	}
}

func TestVectorEnvelopes(t *testing.T) {
	v := loadVectors(t)
	for _, e := range v.Envelopes {
		t.Run(e.Name, func(t *testing.T) {
			ctx := must(symmetricContext(e.ContextArgs))
			equal(t, "context", []byte(ctx.String()), []byte(e.Context))
			plaintext, err := Open(Key(e.Key), ctx, e.Envelope)
			checkError(t, err, e.Error)
			equal(t, "plaintext", plaintext, e.Plaintext)
		})
	}
	for _, e := range v.HPKE {
		t.Run("hpke "+e.Name, func(t *testing.T) {
			ctx := must(hpkeContext(e.ContextArgs))
			equal(t, "context", []byte(ctx.String()), []byte(e.Context))
			key, err := OpenKeyFrom(must(ParsePrivateKey(e.RecipientPrivate)), must(ParsePublicKey(e.SenderPublic)), ctx, e.Envelope)
			checkError(t, err, e.Error)
			if err == nil {
				equal(t, "plaintext", key[:], e.Plaintext)
			}
		})
	}
}

func TestVectorMetadata(t *testing.T) {
	v := loadVectors(t)
	for _, e := range v.Metadata {
		t.Run(e.Name, func(t *testing.T) {
			m, err := DecodeMetadata(e.Plaintext)
			checkError(t, err, e.Error)
			if err != nil {
				return
			}
			got := must(json.Marshal(metadataFields{m.Name, m.Mime, m.Size, m.Modified, m.Description}))
			equal(t, "fields", got, must(json.Marshal(e.Fields)))
			var rewritten map[string]any
			if err := json.Unmarshal(must(m.Encode()), &rewritten); err != nil {
				t.Fatal(err)
			}
			for name, want := range e.Unknown {
				equal(t, name, must(json.Marshal(rewritten[name])), must(json.Marshal(want)))
			}
		})
	}
	for _, n := range v.DiskNames {
		if err := CheckDiskName(n.Input); (err == nil) != n.Safe {
			t.Fatalf("%q: got %v", n.Input, err)
		}
	}
}

func TestVectorContents(t *testing.T) {
	v := loadVectors(t)
	byName := map[string]contentVector{}
	for _, c := range v.Contents {
		byName[c.Name] = c
		t.Run(c.Name, func(t *testing.T) {
			m, err := OpenManifest(Key(c.ContentKey), must(ParseID(c.ContentID)), c.Manifest, c.ChunkSize, c.ChunkCount)
			checkError(t, err, "")
			equal(t, "manifest", m.encode(), c.ManifestPlain)
			equal(t, "root", m.Root[:], c.Root)
			records := c.records()
			for i, r := range c.Records {
				equal(t, "aad", chunkAAD(must(ParseID(c.ContentID)), r.Index, c.ChunkSize), r.AAD)
				hash := RecordHash(records[i])
				equal(t, "record hash", hash[:], r.SHA256)
				if r.Record != nil {
					equal(t, "record", records[i], r.Record)
				}
			}
			var out bytes.Buffer
			checkError(t, decryptRecords(c, m, records, &out), "")
			sum := sha256.Sum256(out.Bytes())
			equal(t, "plaintext hash", sum[:], c.PlaintextSHA256)
		})
	}
	for _, c := range v.ContentsInvalid {
		t.Run(c.Name, func(t *testing.T) {
			base := byName[c.Content]
			m := must(OpenManifest(Key(base.ContentKey), must(ParseID(base.ContentID)), base.Manifest, base.ChunkSize, base.ChunkCount))
			original := base.records()
			records := make([][]byte, 0, len(c.Order))
			for _, i := range c.Order {
				records = append(records, original[i])
			}
			if ch := c.Change; ch != nil {
				record := slices.Clone(records[ch.Position])
				switch ch.Op {
				case "flip":
					record[ch.Offset] ^= 1
				case "truncate":
					record = record[:ch.Size]
				case "reencrypt":
					i := c.Order[ch.Position]
					start := i * int(base.ChunkSize)
					plaintext := patternBytes(int(base.PlaintextSize))
					chunk := plaintext[start:min(len(plaintext), start+int(base.ChunkSize))]
					record = sealFixed(base.ContentKey, ch.Nonce, base.Records[i].AAD, chunk)
				default:
					t.Fatalf("unknown change %q", ch.Op)
				}
				records[ch.Position] = record
			}
			checkError(t, decryptRecords(base, m, records, io.Discard), c.Error)
		})
	}
	for _, c := range v.ManifestsInvalid {
		t.Run("manifest "+c.Name, func(t *testing.T) {
			_, err := OpenManifest(Key(c.ContentKey), must(ParseID(c.ContentID)), c.Envelope, c.ChunkSize, c.ChunkCount)
			checkError(t, err, c.Error)
		})
	}
}

func decryptRecords(c contentVector, m Manifest, records [][]byte, dst io.Writer) error {
	return DecryptStream(Key(c.ContentKey), must(ParseID(c.ContentID)), m, func(index uint32) ([]byte, error) {
		if int(index) >= len(records) {
			return nil, io.EOF
		}
		return records[index], nil
	}, dst)
}
