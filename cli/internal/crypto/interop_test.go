package crypto

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"testing"
)

var (
	interopOut = flag.String("interop-out", "", "write fresh random output to this absolute path")
	interopIn  = flag.String("interop-in", "", "open output of another implementation from this absolute path")
)

type interopFile struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	Producer  string            `json:"producer"`
	Passwords []passwordVector  `json:"passwords"`
	Envelopes []envelopeVector  `json:"envelopes"`
	HPKE      []hpkeVector      `json:"hpke"`
	Metadata  []interopMetadata `json:"metadata"`
	Contents  []interopContent  `json:"contents"`
}

type interopMetadata struct {
	Name     string         `json:"name"`
	NodeID   string         `json:"node_id"`
	NodeKey  b64            `json:"node_key"`
	Envelope b64            `json:"envelope"`
	Fields   metadataFields `json:"fields"`
}

type interopContent struct {
	Name          string `json:"name"`
	ContentID     string `json:"content_id"`
	ContentKey    b64    `json:"content_key"`
	ChunkSize     uint32 `json:"chunk_size"`
	ChunkCount    uint32 `json:"chunk_count"`
	PlaintextSize uint64 `json:"plaintext_size"`
	Manifest      b64    `json:"manifest"`
	Records       []b64  `json:"records"`
}

func randomInterop(t *testing.T) *interopFile {
	t.Helper()
	f := &interopFile{Format: "pavilion-interop", Version: 1, Producer: "go"}
	id := func() string { return NewID().String() }

	params, salt, password := DefaultPasswordParams(), NewPasswordSalt(), "fake interop \ufb01 password"
	master := must(DeriveMaster(password, salt, params))
	f.Passwords = []passwordVector{{"random salt", password, salt, params.Memory, params.Time, params.Parallelism, master[:]}}

	account, device := must(NewPrivateKey()), must(NewPrivateKey())
	for _, args := range []contextArgs{
		{Kind: "vault-key/password", UserID: id(), VaultVersion: 1},
		{Kind: "vault-key/recovery", UserID: id(), VaultVersion: 3},
		{Kind: "account-key", UserID: id()},
		{Kind: "node-key", UserID: id(), NodeID: id()},
		{Kind: "node-meta", NodeID: id()},
		{Kind: "content-key", NodeID: id(), ContentID: id()},
		{Kind: "link", ShareID: id()},
		{Kind: "link-password", ShareID: id()},
		{Kind: "share-owner", UserID: id(), ShareID: id()},
		{Kind: "share-item", ShareID: id(), NodeID: id()},
	} {
		key, secret, ctx := NewKey(), NewKey(), must(symmetricContext(args))
		plaintext := secret[:]
		if args.Kind == "account-key" {
			plaintext = must(account.PKCS8())
		}
		f.Envelopes = append(f.Envelopes, envelopeVector{
			Name: args.Kind, Key: key[:], ContextArgs: args, Context: ctx.String(),
			Plaintext: plaintext, Envelope: must(Seal(key, ctx, plaintext)),
		})
	}
	for _, args := range []contextArgs{
		{Kind: "device", UserID: id(), DeviceID: id(), VaultVersion: 2},
		{Kind: "share", ShareID: id(), OwnerID: id(), RecipientID: id()},
	} {
		secret, ctx := NewKey(), must(hpkeContext(args))
		f.HPKE = append(f.HPKE, hpkeVector{
			Name: args.Kind, RecipientPrivate: must(device.PKCS8()), RecipientPublic: device.Public().Bytes(),
			SenderPublic: account.Public().Bytes(), ContextArgs: args, Context: ctx.String(),
			Plaintext: secret[:], Envelope: must(SealKeyTo(device.Public(), account, ctx, secret)),
		})
	}
	for _, m := range []*Metadata{
		NewFileMetadata("zażółć <&> 🗂.txt", "text/plain", 42, 1767000000000, "line\nbreak"),
		NewFolderMetadata("Folder"),
	} {
		nodeID, key := NewID(), NewKey()
		f.Metadata = append(f.Metadata, interopMetadata{
			Name: m.Name, NodeID: nodeID.String(), NodeKey: key[:], Envelope: must(SealMetadata(key, nodeID, m)),
			Fields: metadataFields{m.Name, m.Mime, m.Size, m.Modified, m.Description},
		})
	}
	for _, size := range []int{0, 1, MinChunkSize, 2*MinChunkSize + 1} {
		contentID, key := NewID(), NewKey()
		c := interopContent{
			Name: fmt.Sprintf("%d bytes", size), ContentID: contentID.String(), ContentKey: key[:],
			ChunkSize: MinChunkSize, PlaintextSize: uint64(size), Records: []b64{},
		}
		m, err := EncryptStream(key, contentID, MinChunkSize, bytes.NewReader(patternBytes(size)), func(_ uint32, record []byte) error {
			c.Records = append(c.Records, record)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		c.ChunkCount, c.Manifest = m.ChunkCount, must(SealManifest(key, contentID, m))
		f.Contents = append(f.Contents, c)
	}
	return f
}

func openInterop(t *testing.T, f *interopFile) {
	t.Helper()
	if f.Format != "pavilion-interop" || f.Version != 1 {
		t.Fatalf("unexpected format %q version %d", f.Format, f.Version)
	}
	if len(f.Passwords) == 0 || len(f.Envelopes) == 0 || len(f.HPKE) == 0 || len(f.Metadata) == 0 || len(f.Contents) == 0 {
		t.Fatal("a list is missing or empty")
	}
	for _, p := range f.Passwords {
		master, err := DeriveMaster(p.Password, p.Salt, PasswordParams{p.Memory, p.Time, p.Parallelism})
		checkError(t, err, "")
		equal(t, p.Name, master[:], p.Master)
	}
	for _, e := range f.Envelopes {
		ctx, err := symmetricContext(e.ContextArgs)
		checkError(t, err, "")
		equal(t, e.Name, []byte(ctx.String()), []byte(e.Context))
		plaintext, err := Open(must(KeyFromBytes(e.Key)), ctx, e.Envelope)
		checkError(t, err, "")
		equal(t, e.Name, plaintext, e.Plaintext)
	}
	for _, e := range f.HPKE {
		ctx, err := hpkeContext(e.ContextArgs)
		checkError(t, err, "")
		equal(t, e.Name, []byte(ctx.String()), []byte(e.Context))
		recipient, err := ParsePKCS8(e.RecipientPrivate)
		checkError(t, err, "")
		equal(t, e.Name, recipient.Public().Bytes(), e.RecipientPublic)
		key, err := OpenKeyFrom(recipient, must(ParsePublicKey(e.SenderPublic)), ctx, e.Envelope)
		checkError(t, err, "")
		equal(t, e.Name, key[:], e.Plaintext)
	}
	for _, e := range f.Metadata {
		m, err := OpenMetadata(must(KeyFromBytes(e.NodeKey)), must(ParseID(e.NodeID)), e.Envelope)
		checkError(t, err, "")
		got := must(json.Marshal(metadataFields{m.Name, m.Mime, m.Size, m.Modified, m.Description}))
		equal(t, e.Name, got, must(json.Marshal(e.Fields)))
	}
	for _, c := range f.Contents {
		contentID, key := must(ParseID(c.ContentID)), must(KeyFromBytes(c.ContentKey))
		m, err := OpenManifest(key, contentID, c.Manifest, c.ChunkSize, c.ChunkCount)
		checkError(t, err, "")
		if m.PlaintextSize != c.PlaintextSize || int(m.ChunkCount) != len(c.Records) {
			t.Fatalf("%s: unexpected manifest %+v", c.Name, m)
		}
		var out bytes.Buffer
		err = DecryptStream(key, contentID, m, func(index uint32) ([]byte, error) { return c.Records[index], nil }, &out)
		checkError(t, err, "")
		if !bytes.Equal(out.Bytes(), patternBytes(int(c.PlaintextSize))) {
			t.Fatalf("%s: plaintext differs", c.Name)
		}
	}
}

func TestInteropRoundTrip(t *testing.T) {
	var f interopFile
	if err := json.Unmarshal(must(json.Marshal(randomInterop(t))), &f); err != nil {
		t.Fatal(err)
	}
	openInterop(t, &f)
}

func TestInteropWrite(t *testing.T) {
	if *interopOut == "" {
		t.Skip("-interop-out is not set")
	}
	if err := os.WriteFile(*interopOut, must(json.Marshal(randomInterop(t))), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInteropOpen(t *testing.T) {
	if *interopIn == "" {
		t.Skip("-interop-in is not set")
	}
	data, err := os.ReadFile(*interopIn)
	if err != nil {
		t.Fatal(err)
	}
	var f interopFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	openInterop(t, &f)
}
