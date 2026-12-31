package api

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"pavilion/server/internal/auth"
	"pavilion/server/internal/devices"
	"pavilion/server/internal/encryption"
)

const (
	rotationBodyLimit  = 256 << 20
	rotationNodeBytes  = 512
	rotationValueLimit = 64 << 10 // for one field or one node
	rotationTimeout    = 30 * time.Minute
	rotationGrace      = 30 * time.Second
	rotationMinSpeed   = 64 << 10 // bytes per second
	rotationMemory     = 128 << 20
	rotationSmallList  = 1 << 20
)

var errRotationOrder = BadRequest("nodes must be the last field")

type rotationBody struct {
	currentAuthKey, deviceEnvelope, authKey, passwordEnvelope, recoveryEnvelope, recoveryAuth, accountPrivate Bytes

	fromVersion int64
	kdf         kdfView
	safes       []safeReplacementView
}

// Holds only the previous hash so that all safes together fit into rotationValueLimit.
type safeReplacementView struct {
	ID           string `json:"id"`
	PreviousHash Bytes  `json:"previous_sha256"`
	Header       Bytes  `json:"header"`
}

func rotationLimit(nodes int) int64 {
	return min(DefaultBodyLimit+int64(nodes)*rotationNodeBytes, rotationBodyLimit)
}

// rotateVault holds nothing that other requests wait for until the password is proven.
func (a *authHandlers) rotateVault(w http.ResponseWriter, r *http.Request) error {
	if !isJSON(r) {
		return BadRequest("Content-Type must be application/json")
	}
	p := caller(r)
	nodeCount, err := devices.CountNodes(r.Context(), a.db.Read(), p.UserID)
	if err != nil {
		return err
	}
	shareCount, err := devices.CountShareKeys(r.Context(), a.db.Read(), p.UserID)
	if err != nil {
		return err
	}
	limit := rotationLimit(nodeCount + shareCount)
	if r.ContentLength > limit {
		return TooLarge(fmt.Sprintf("request body exceeds %d bytes", limit))
	}
	setDeadlines(w, rotationGrace, 2*rotationTimeout)
	in := newRotationReader(w, http.MaxBytesReader(w, r.Body, limit))
	var body rotationBody
	list, err := in.fields(&body)
	if err != nil {
		return err
	}
	if err := body.check(); err != nil {
		return err
	}
	proof, err := a.auth.ProvePassword(r.Context(), p, body.currentAuthKey, ClientIP(r))
	if err != nil {
		return err
	}

	release, ok := a.rotations.Try(p.UserID)
	if !ok {
		return RateLimited(5 * time.Second)
	}
	defer release()
	size := devices.NodeKeysSize(nodeCount + shareCount)
	if size <= rotationSmallList {
		size = 0
	}
	if !a.rotationMemory.take(size) {
		return RateLimited(5 * time.Second)
	}
	defer a.rotationMemory.give(size)
	if err := a.rotationRate.Allow(p.UserID, auth.RotationRule); err != nil {
		return err
	}
	nodes, shares := devices.NewNodeKeys(nodeCount), devices.NewNodeKeys(shareCount)
	if list == "shares" {
		if err := in.list(list, shares); err != nil {
			return err
		}
		if token, err := in.json.ReadToken(); err != nil || token.Kind() != '"' || token.String() != "nodes" {
			return errRotationOrder
		}
	}
	if err := in.list("nodes", nodes); err != nil {
		return err
	}
	if err := in.end(); err != nil {
		return err
	}
	if nodes.Repeated() || shares.Repeated() {
		return BadRequest("nodes or shares contains an ID twice")
	}
	if err := a.auth.RotateVault(r.Context(), p, auth.VaultRotation{
		Proof: proof, FromVersion: body.fromVersion, Nodes: nodes, Shares: shares, Safes: body.safeHeaders(), DeviceEnvelope: body.deviceEnvelope,
		KDF: body.kdf.kdf(), AuthKey: body.authKey, PasswordEnvelope: body.passwordEnvelope, RecoveryEnvelope: body.recoveryEnvelope,
		RecoveryAuth: body.recoveryAuth, AccountPrivate: body.accountPrivate,
	}, ClientIP(r)); err != nil {
		return err
	}
	return noContent(w, nil)
}

func (b *rotationBody) safeHeaders() []devices.SafeReplacement {
	out := make([]devices.SafeReplacement, len(b.safes))
	for i, s := range b.safes {
		out[i] = devices.SafeReplacement{ID: s.ID, PreviousHash: s.PreviousHash, Header: s.Header}
	}
	return out
}

func (b *rotationBody) check() error {
	for _, s := range b.safes {
		if err := firstError(checkKey("safes/previous_sha256", s.PreviousHash), checkEnvelope("safes/header", encryption.ValidSafeHeader(s.Header))); err != nil {
			return err
		}
	}
	return firstError(
		checkKey("current_auth_key", b.currentAuthKey),
		checkEnvelope("device_envelope", encryption.ValidHPKE(b.deviceEnvelope)),
		checkEnvelope("kdf", b.kdf.kdf().Validate()),
		checkKey("auth_key", b.authKey),
		checkSealedKey("vault_password_envelope", b.passwordEnvelope),
		checkSealedKey("vault_recovery_envelope", b.recoveryEnvelope),
		checkKey("recovery_auth", b.recoveryAuth),
		checkEnvelope("account_private_envelope", encryption.ValidPrivateKey(b.accountPrivate)),
	)
}

// memoryBudget bounds what all large requests of one kind take together.
type memoryBudget struct{ used atomic.Int64 }

func (m *memoryBudget) take(n int64) bool { return m.reserve(n, rotationMemory) }

func (m *memoryBudget) reserve(n, limit int64) bool {
	if m.used.Add(n) <= limit || n == 0 {
		return true
	}
	m.used.Add(-n)
	return false
}

func (m *memoryBudget) give(n int64) { m.used.Add(-n) }

var errValueTooLarge = errors.New("a value is too large")

// Cuts off senders below the minimum speed and values above the limit.
type pacedReader struct {
	body    io.Reader
	control *http.ResponseController
	start   time.Time
	total   int64
	allowed int64
}

func newPacedReader(w http.ResponseWriter, body io.Reader, allowed int64) *pacedReader {
	return &pacedReader{body: body, control: http.NewResponseController(w), start: time.Now(), allowed: allowed}
}

func (p *pacedReader) Read(b []byte) (int, error) {
	if p.total >= p.allowed {
		return 0, errValueTooLarge
	}
	due := rotationGrace + time.Duration(p.total)*time.Second/rotationMinSpeed
	p.control.SetReadDeadline(p.start.Add(min(due, rotationTimeout)))
	n, err := p.body.Read(b[:min(int64(len(b)), p.allowed-p.total)])
	p.total += int64(n)
	return n, err
}

// rotationReader decodes the body as a stream, so that its memory does not depend on the body.
type rotationReader struct {
	source *pacedReader
	json   *jsontext.Decoder
}

func newRotationReader(w http.ResponseWriter, body io.Reader) *rotationReader {
	source := newPacedReader(w, body, rotationValueLimit)
	return &rotationReader{source, jsontext.NewDecoder(source)}
}

func (r *rotationReader) decode(into any) error {
	r.source.allowed = r.json.InputOffset() + rotationValueLimit
	if err := json.UnmarshalDecode(r.json, into, json.RejectUnknownMembers(true)); err != nil {
		return streamError(err)
	}
	return nil
}

func (r *rotationReader) expect(kind jsontext.Kind) error {
	token, err := r.json.ReadToken()
	if err != nil || token.Kind() != kind {
		return streamError(err)
	}
	return nil
}

// fields stops at the first of the long lists and returns its name.
func (r *rotationReader) fields(b *rotationBody) (list string, err error) {
	fields := map[string]any{
		"current_auth_key": &b.currentAuthKey, "from_version": &b.fromVersion, "device_envelope": &b.deviceEnvelope, "kdf": &b.kdf,
		"auth_key": &b.authKey, "vault_password_envelope": &b.passwordEnvelope, "vault_recovery_envelope": &b.recoveryEnvelope,
		"recovery_auth": &b.recoveryAuth, "account_private_envelope": &b.accountPrivate,
		"safes": &b.safes,
	}
	if err := r.expect('{'); err != nil {
		return "", err
	}
	for {
		token, err := r.json.ReadToken()
		if err != nil {
			return "", streamError(err)
		}
		if token.Kind() == '}' {
			return "", errRotationOrder
		}
		name := token.String()
		if name == "nodes" || name == "shares" {
			return name, nil
		}
		field, known := fields[name]
		if !known {
			return "", BadRequest("invalid JSON")
		}
		if err := r.decode(field); err != nil {
			return "", err
		}
	}
}

func (r *rotationReader) list(name string, into *devices.NodeKeys) error {
	if err := r.expect('['); err != nil {
		return err
	}
	for r.json.PeekKind() != ']' {
		var n nodeKeyView
		if err := r.decode(&n); err != nil {
			return err
		}
		if err := encryption.ValidSymmetric(n.KeyEnvelope, encryption.KeyLen); err != nil {
			return checkEnvelope(fmt.Sprintf("%s/%d/key_envelope", name, into.Len()), err)
		}
		if err := into.Add(n.ID, n.KeyEnvelope); err != nil {
			return err
		}
	}
	return r.expect(']')
}

func (r *rotationReader) end() error {
	if r.json.PeekKind() == '"' {
		return errRotationOrder
	}
	if err := r.expect('}'); err != nil {
		return err
	}
	if _, err := r.json.ReadToken(); err != io.EOF {
		return streamError(err)
	}
	return nil
}

// streamError accepts nil for a token that is valid but not expected.
func streamError(err error) error {
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		return bodyError(err)
	}
	switch {
	case errors.Is(err, errValueTooLarge):
		return TooLarge(errValueTooLarge.Error())
	case errors.Is(err, os.ErrDeadlineExceeded):
		return BadRequest("the request body arrived too slowly")
	}
	return jsonError(err)
}
