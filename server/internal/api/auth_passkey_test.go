package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const (
	flagPresent  = 0x01
	flagVerified = 0x04
	flagAttested = 0x40
)

// authenticator is a software passkey with the "none" attestation format.
type authenticator struct {
	t      *testing.T
	key    *ecdsa.PrivateKey
	id     []byte
	user   []byte
	origin string
	flags  byte
	count  uint32
}

func newAuthenticator(t *testing.T) *authenticator {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	rand.Read(id)
	return &authenticator{t: t, key: key, id: id, origin: "https://cloud.example", flags: flagPresent | flagVerified}
}

func (a *authenticator) clientData(kind string, options obj) []byte {
	raw, err := json.Marshal(obj{"type": kind, "challenge": options["challenge"], "origin": a.origin, "crossOrigin": false})
	if err != nil {
		a.t.Fatal(err)
	}
	return raw
}

func (a *authenticator) data(flags byte, attested []byte) []byte {
	rp := sha256.Sum256([]byte("cloud.example"))
	return slices.Concat(rp[:], []byte{flags}, binary.BigEndian.AppendUint32(nil, a.count), attested)
}

func (a *authenticator) create(options obj) obj {
	a.user = decode64(a.t, options["user"].(obj)["id"])
	point, err := a.key.PublicKey.Bytes()
	if err != nil {
		a.t.Fatal(err)
	}
	// COSE key in CBOR: {1: 2, 3: -7, -1: 1, -2: x, -3: y}.
	cose := slices.Concat([]byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}, point[1:33], []byte{0x22, 0x58, 0x20}, point[33:])
	attested := slices.Concat(make([]byte, 16), []byte{0, byte(len(a.id))}, a.id, cose)
	data := a.data(a.flags|flagAttested, attested)
	// CBOR: {"fmt": "none", "attStmt": {}, "authData": data}.
	object := slices.Concat([]byte{0xa3, 0x63}, []byte("fmt"), []byte{0x64}, []byte("none"), []byte{0x67}, []byte("attStmt"), []byte{0xa0},
		[]byte{0x68}, []byte("authData"), []byte{0x58, byte(len(data))}, data)
	return obj{"id": b64(a.id), "rawId": b64(a.id), "type": "public-key", "clientExtensionResults": obj{},
		"response": obj{"clientDataJSON": b64(a.clientData("webauthn.create", options)), "attestationObject": b64(object)}}
}

func (a *authenticator) get(options obj) obj {
	client := a.clientData("webauthn.get", options)
	data := a.data(a.flags, nil)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(slices.Concat(data, clientHash[:]))
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		a.t.Fatal(err)
	}
	return obj{"id": b64(a.id), "rawId": b64(a.id), "type": "public-key", "clientExtensionResults": obj{},
		"response": obj{"clientDataJSON": b64(client), "authenticatorData": b64(data), "signature": b64(signature), "userHandle": b64(a.user)}}
}

func (p *person) addPasskey(a *authenticator) {
	p.s.t.Helper()
	begin := p.want(200, "POST", "/account/passkeys/begin", obj{"current_auth_key": p.authKey})
	p.want(201, "POST", "/account/passkeys/finish", obj{"challenge_id": begin["challenge_id"], "name": "Key", "credential": a.create(begin["options"].(obj))})
}

func passkeyLogin(b *webClient, a *authenticator) obj {
	b.s.t.Helper()
	begin := b.want(200, "POST", "/auth/passkey/begin", obj{})
	return obj{"challenge_id": begin["challenge_id"], "credential": a.get(begin["options"].(obj))}
}

func TestPasskeyRegistration(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	other := s.member("other")
	p.wantCode("forbidden", "POST", "/account/passkeys/begin", obj{"current_auth_key": random32()})
	begin := p.want(200, "POST", "/account/passkeys/begin", obj{"current_auth_key": p.authKey})
	options := begin["options"].(obj)
	selection := options["authenticatorSelection"].(obj)
	if selection["residentKey"] != "required" || selection["userVerification"] != "required" || options["rp"].(obj)["id"] != "cloud.example" {
		t.Fatalf("options = %v", options)
	}
	a := newAuthenticator(t)
	finish := obj{"challenge_id": begin["challenge_id"], "name": "Key", "credential": a.create(options)}
	other.wantCode("bad_request", "POST", "/account/passkeys/finish", finish)
	p.want(201, "POST", "/account/passkeys/finish", finish)
	p.wantCode("bad_request", "POST", "/account/passkeys/finish", finish)

	for name, change := range map[string]func(*authenticator){
		"not verified": func(a *authenticator) { a.flags = flagPresent },
		"other origin": func(a *authenticator) { a.origin = "https://evil.example" },
	} {
		bad := newAuthenticator(t)
		change(bad)
		begin := p.want(200, "POST", "/account/passkeys/begin", obj{"current_auth_key": p.authKey})
		if len(begin["options"].(obj)["excludeCredentials"].([]any)) != 1 {
			t.Error("existing passkeys are not excluded")
		}
		code, _ := p.send(p.request("POST", "/account/passkeys/finish",
			obj{"challenge_id": begin["challenge_id"], "name": "Key", "credential": bad.create(begin["options"].(obj))}))
		if code != 400 {
			t.Errorf("%s = %d", name, code)
		}
	}

	list := p.want(200, "GET", "/account/passkeys", nil)["passkeys"].([]any)
	if len(list) != 1 || list[0].(obj)["name"] != "Key" || list[0].(obj)["last_used_at"] != nil {
		t.Fatalf("passkeys = %v", list)
	}
	id := list[0].(obj)["id"].(string)
	other.wantCode("not_found", "DELETE", "/account/passkeys/"+id, nil)
	p.want(204, "DELETE", "/account/passkeys/"+id, nil)
	s.browser().wantCode("unauthorized", "POST", "/auth/passkey/finish", passkeyLogin(s.browser(), a))
}

func TestPasskeysAreBounded(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	begin := func() obj { return p.want(200, "POST", "/account/passkeys/begin", obj{"current_auth_key": p.authKey}) }
	finish := func(begin obj) obj {
		return obj{"challenge_id": begin["challenge_id"], "name": "Key", "credential": newAuthenticator(t).create(begin["options"].(obj))}
	}
	large := finish(begin())
	large["credential"].(obj)["pad"] = strings.Repeat("x", publicBodyLimit)
	p.wantCode("too_large", "POST", "/account/passkeys/finish", large)

	early := begin()
	for range 20 {
		p.addPasskey(newAuthenticator(t))
	}
	p.wantCode("conflict", "POST", "/account/passkeys/begin", obj{"current_auth_key": p.authKey})
	p.wantCode("conflict", "POST", "/account/passkeys/finish", finish(early))
	if n := s.number(`SELECT count(*) FROM passkeys`); n != 20 {
		t.Errorf("%d passkeys", n)
	}
}

func TestPasskeyLogin(t *testing.T) {
	s := newSite(t)
	p := s.admin()
	a := newAuthenticator(t)
	p.addPasskey(a)

	a.count = 5
	b := s.browser()
	login := passkeyLogin(b, a)
	st := b.want(200, "POST", "/auth/passkey/finish", login)
	if st["user"].(obj)["id"] != p.id || st["device"] != nil || st["vault"] != nil {
		t.Fatalf("session = %v", st)
	}
	b.wantCode("device_required", "GET", "/vault/keys", nil)
	s.browser().wantCode("unauthorized", "POST", "/auth/passkey/finish", login)

	a.count = 6
	if st := p.want(200, "POST", "/auth/passkey/finish", passkeyLogin(p.webClient, a)); st["vault"] == nil {
		t.Fatal("a registered browser must keep its device")
	}

	fails := func(name string, a *authenticator) {
		t.Helper()
		guest := s.browser()
		if code, _ := guest.send(guest.request("POST", "/auth/passkey/finish", passkeyLogin(guest, a))); code != 401 {
			t.Errorf("%s = %d", name, code)
		}
	}
	fails("repeated counter", a)
	if s.number(`SELECT count(*) FROM events WHERE type = 'passkey_clone_suspected'`) != 1 {
		t.Error("the clone was not recorded")
	}
	a.count = 7
	for name, change := range map[string]func(*authenticator){
		"not verified":    func(x *authenticator) { x.flags = flagPresent },
		"other origin":    func(x *authenticator) { x.origin = "https://evil.example" },
		"other key":       func(x *authenticator) { x.key = newAuthenticator(t).key },
		"unknown user":    func(x *authenticator) { x.user = make([]byte, 16) },
		"unknown passkey": func(x *authenticator) { x.id = make([]byte, 32) },
	} {
		bad := *a
		change(&bad)
		fails(name, &bad)
	}
	s.exec(`UPDATE users SET disabled = 1`)
	fails("disabled user", a)
}
