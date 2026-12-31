package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

const testPassword = " correct horse battery "

var (
	testKDF    = api.KDF{Alg: "argon2id", M: 65536, T: 3, P: 1, Salt: crypto.NewPasswordSalt()}
	testMaster = sync.OnceValue(func() crypto.Key {
		return must(crypto.DeriveMaster(testPassword, testKDF.Salt, crypto.DefaultPasswordParams()))
	})
)

// owner plays the web application; its password is testPassword.
type owner struct {
	userID  crypto.ID
	account crypto.PrivateKey
	vault   crypto.Key
	version uint64
}

func newOwner() *owner {
	return &owner{crypto.NewID(), must(crypto.NewPrivateKey()), crypto.NewKey(), 1}
}

func (o *owner) passwordEnvelope() []byte {
	return must(crypto.SealKey(crypto.PasswordWrapKey(testMaster()), crypto.VaultKeyPasswordContext(o.userID, o.version), o.vault))
}

func (o *owner) sealFor(device api.Device) []byte {
	key := must(crypto.ParsePublicKey(device.PublicKey))
	return must(crypto.SealKeyTo(key, o.account, crypto.DeviceContext(o.userID, device.ID, o.version), o.vault))
}

func (o *owner) accountEnvelope() []byte {
	return must(crypto.Seal(crypto.AccountWrapKey(o.vault), crypto.AccountKeyContext(o.userID), must(o.account.Marshal())))
}

func (o *owner) nodeKey(n api.Node) crypto.Key {
	return must(crypto.OpenKey(crypto.NodeWrapKey(o.vault), crypto.NodeKeyContext(o.userID, n.ID), n.KeyEnvelope))
}

func (o *owner) name(n api.Node) string {
	return must(crypto.OpenMetadata(o.nodeKey(n), n.ID, n.MetaEnvelope)).Name
}

type fakeUpload struct {
	api.NewUpload
	chunks map[uint32][]byte
}

type fakeServer struct {
	*httptest.Server
	*owner
	t *testing.T

	mu       sync.Mutex
	token    string
	scopes   []string
	disabled bool
	device   *api.Device
	envelope []byte
	nodes    map[crypto.ID]*api.Node
	uploads  map[crypto.ID]*fakeUpload
	contents map[crypto.ID][][]byte
	puts     int
	requests []string
	// before may answer a request itself; after may cut the connection once the request took effect.
	before func(w http.ResponseWriter, r *http.Request) bool
	after  func(r *http.Request) bool
}

var allScopes = []string{"files:read", "files:write", "files:delete", "folders:write"}

func newFakeServer(t *testing.T) *fakeServer {
	f := &fakeServer{
		owner: newOwner(), t: t, scopes: allScopes,
		token:    "pvl_" + crypto.NewID().String() + "_" + crypto.EncodeBase64(bytes.Repeat([]byte{0xff}, 32)),
		nodes:    map[crypto.ID]*api.Node{},
		uploads:  map[crypto.ID]*fakeUpload{},
		contents: map[crypto.ID][][]byte{},
	}
	f.Server = httptest.NewTLSServer(f)
	t.Cleanup(f.Close)
	return f
}

type fakeError struct {
	status int
	code   string
}

func writeFakeError(w http.ResponseWriter, e fakeError) {
	w.WriteHeader(e.status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": e.code, "message": "fake " + e.code}})
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/external")
	f.requests = append(f.requests, r.Method+" "+path)
	if f.before != nil && f.before(w, r) {
		return
	}
	cut := false
	defer func() {
		if e, ok := recover().(fakeError); ok {
			writeFakeError(w, e)
		}
		if cut {
			panic(http.ErrAbortHandler)
		}
	}()
	out, status := f.handle(r, path, body)
	if f.after != nil && f.after(r) {
		cut = true
		return
	}
	if record, ok := out.([]byte); ok {
		w.Write(record)
		return
	}
	w.WriteHeader(status)
	if out != nil {
		json.NewEncoder(w).Encode(out)
	}
}

// stopClient cancels first and then cuts the connection, so no answer can win against the cancellation.
func stopClient(cancel context.CancelFunc) {
	cancel()
	panic(http.ErrAbortHandler)
}

func check(ok bool, status int, code string) {
	if !ok {
		panic(fakeError{status, code})
	}
}

func decode[T any](body []byte) T {
	var out T
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	check(dec.Decode(&out) == nil, 400, "bad_request")
	return out
}

func (f *fakeServer) need(scope string) {
	check(slices.Contains(f.scopes, scope), 403, "insufficient_scope")
}

func (f *fakeServer) node(id string) *api.Node {
	n := f.nodes[must(crypto.ParseID(id))]
	check(n != nil, 404, "not_found")
	return n
}

func (f *fakeServer) live(n *api.Node) bool {
	for n.ParentID != nil {
		if n.TrashedAt != nil {
			return false
		}
		n = f.nodes[*n.ParentID]
	}
	return n.TrashedAt == nil
}

func (f *fakeServer) list(keep func(*api.Node) bool) map[string][]*api.Node {
	out := []*api.Node{}
	for _, id := range slices.SortedFunc(maps.Keys(f.nodes), func(a, b crypto.ID) int { return bytes.Compare(a[:], b[:]) }) {
		if n := f.nodes[id]; f.live(n) && keep(n) {
			out = append(out, n)
		}
	}
	return map[string][]*api.Node{"nodes": out}
}

func (f *fakeServer) handle(r *http.Request, path string, body []byte) (any, int) {
	check(!f.disabled, 403, "external_api_disabled")
	check(r.Header.Get("Authorization") == "Bearer "+f.token, 401, "unauthorized")
	part := strings.Split(strings.Trim(path, "/"), "/")
	switch route := r.Method + " " + part[0]; {
	case route == "GET me":
		me := api.Me{
			User: api.User{ID: f.userID, Username: "alice", UsedBytes: 2048}, AccountPublicKey: f.account.Public().Bytes(),
			KDF: testKDF, Scopes: f.scopes, Device: f.device,
		}
		if f.device != nil {
			me.Vault = &api.Vault{Version: f.version, DeviceEnvelope: f.envelope, AccountPrivateEnvelope: f.accountEnvelope()}
		}
		return me, 200
	case route == "POST vault":
		f.checkPassword(decode[struct {
			AuthKey api.Bytes `json:"current_auth_key"`
		}](body).AuthKey)
		return api.SealedVault{Version: f.version, PasswordEnvelope: f.passwordEnvelope(), AccountPrivateEnvelope: f.accountEnvelope()}, 200
	case route == "POST devices":
		in := decode[api.DeviceRegistration](body)
		f.checkPassword(in.CurrentAuthKey)
		check(in.VaultVersion == f.version && (f.device == nil || f.device.ID == in.Device.ID), 409, "conflict")
		f.device = &api.Device{ID: in.Device.ID, Name: in.Device.Name, Kind: "cli", PublicKey: in.Device.PublicKey}
		f.envelope = in.Device.Envelope
		return f.device, 200
	}
	check(f.device != nil, 403, "device_required")
	if part[0] == "uploads" {
		f.need("files:write")
		return f.handleUploads(r.Method, part[1:], r.Header, body)
	}
	check(part[0] == "nodes", 404, "not_found")
	return f.handleNodes(r, part[1:], body)
}

func (f *fakeServer) handleNodes(r *http.Request, part []string, body []byte) (any, int) {
	now := time.Now().UnixMilli()
	switch {
	case r.Method == "GET" && len(part) == 0:
		f.need("files:read")
		if r.URL.Query().Get("view") == "all" {
			return f.list(func(*api.Node) bool { return true }), 200
		}
		parent := r.URL.Query().Get("parent")
		return f.list(func(n *api.Node) bool {
			return (n.ParentID == nil && parent == "root") || (n.ParentID != nil && n.ParentID.String() == parent)
		}), 200
	case r.Method == "POST" && len(part) == 0:
		f.need("folders:write")
		in := decode[api.NewFolder](body)
		check(in.VaultVersion == f.version, 409, "conflict")
		if f.nodes[in.ID] == nil {
			f.nodes[in.ID] = &api.Node{ID: in.ID, ParentID: in.ParentID, Kind: "folder", KeyEnvelope: in.KeyEnvelope, MetaEnvelope: in.MetaEnvelope, Revision: 1}
		}
		return f.nodes[in.ID], 200
	}
	n := f.node(part[0])
	switch {
	case r.Method == "GET" && len(part) == 1:
		f.need("files:read")
		return n, 200
	case r.Method == "GET" && len(part) == 5:
		f.need("files:read")
		check(n.Content != nil && n.Content.ID.String() == part[2], 404, "not_found")
		records := f.contents[n.Content.ID]
		i := must(strconv.Atoi(part[4]))
		check(i < len(records), 404, "not_found")
		return records[i], 200
	case r.Method == "POST" && part[1] == "copy":
		f.need("files:write")
		in := decode[api.NewCopy](body)
		if existing := f.nodes[in.ID]; existing != nil {
			check(bytes.Equal(existing.MetaEnvelope, in.MetaEnvelope), 409, "conflict")
			return existing, 200
		}
		check(n.TrashedAt == nil, 404, "not_found")
		check(n.Content.ID == in.ContentID && in.VaultVersion == f.version, 409, "conflict")
		content := *n.Content
		content.KeyEnvelope = in.ContentKeyEnvelope
		f.nodes[in.ID] = &api.Node{
			ID: in.ID, ParentID: in.ParentID, Kind: "file", KeyEnvelope: in.KeyEnvelope, MetaEnvelope: in.MetaEnvelope, Content: &content, Revision: 1,
		}
		return f.nodes[in.ID], 200
	case r.Method == "PATCH":
		f.need(map[string]string{"file": "files:write", "folder": "folders:write"}[n.Kind])
		in := decode[map[string]json.RawMessage](body)
		check(string(in["revision"]) == strconv.FormatInt(n.Revision, 10), 409, "conflict")
		if raw, ok := in["parent_id"]; ok {
			n.ParentID = decode[*crypto.ID](raw)
		}
		n.MetaEnvelope = decode[api.Bytes](in["meta_envelope"])
		n.Revision++
		return n, 200
	case r.Method == "POST" && part[1] == "trash":
		f.need("files:delete")
		check(n.TrashedAt == nil, 404, "not_found")
		n.TrashedAt = &now
		n.Revision++
		return n, 200
	case r.Method == "DELETE":
		f.need("files:delete")
		check(n.TrashedAt != nil, 409, "conflict")
		delete(f.nodes, n.ID)
		return nil, 204
	}
	panic(fakeError{404, "not_found"})
}

func (f *fakeServer) handleUploads(method string, part []string, header http.Header, body []byte) (any, int) {
	if len(part) == 0 {
		in := decode[api.NewUpload](body)
		if f.uploads[in.ContentID] == nil {
			f.uploads[in.ContentID] = &fakeUpload{in, map[uint32][]byte{}}
		}
		return api.Upload{NewUpload: in, Received: []uint32{}}, 200
	}
	id := must(crypto.ParseID(part[0]))
	u := f.uploads[id]
	if u == nil && method == "POST" {
		for _, n := range f.nodes {
			if n.Content != nil && n.Content.ID == id {
				return n, 200
			}
		}
	}
	check(u != nil, 404, "not_found")
	switch {
	case method == "GET":
		return api.Upload{NewUpload: u.NewUpload, Received: slices.Sorted(maps.Keys(u.chunks))}, 200
	case method == "DELETE":
		delete(f.uploads, id)
		return nil, 204
	case method == "PUT":
		sum := sha256.Sum256(body)
		check(header.Get("X-Chunk-SHA256") == hex.EncodeToString(sum[:]), 400, "bad_request")
		u.chunks[uint32(must(strconv.Atoi(part[2])))] = body
		f.puts++
		return nil, 204
	}
	in := decode[api.Commit](body)
	root, size := sha256.New(), int64(0)
	var records [][]byte
	for i := range u.ChunkCount {
		check(u.chunks[i] != nil, 409, "conflict")
		sum := sha256.Sum256(u.chunks[i])
		root.Write(sum[:])
		size += int64(len(u.chunks[i]))
		records = append(records, u.chunks[i])
	}
	check(bytes.Equal(root.Sum(nil), in.RecordsRoot) && size == u.EncryptedSize, 409, "conflict")
	n := f.nodes[u.NodeID]
	if n == nil {
		check(in.VaultVersion == f.version, 409, "conflict")
		n = &api.Node{ID: u.NodeID, ParentID: u.ParentID, Kind: "file", KeyEnvelope: in.KeyEnvelope}
		f.nodes[n.ID] = n
	} else {
		check(in.Revision == n.Revision, 409, "conflict")
	}
	n.Revision++
	n.MetaEnvelope = in.MetaEnvelope
	n.Content = &api.Content{
		ID: id, EncryptedSize: size, ChunkSize: u.ChunkSize, ChunkCount: u.ChunkCount,
		KeyEnvelope: in.ContentKeyEnvelope, ManifestEnvelope: in.ManifestEnvelope,
	}
	f.contents[id] = records
	delete(f.uploads, id)
	return n, 200
}

func (f *fakeServer) checkPassword(authKey []byte) {
	want := crypto.AuthKey(testMaster())
	check(bytes.Equal(authKey, want[:]), 403, "forbidden")
}

// put stores a file as the web application would; an empty parent path is the root.
func (f *fakeServer) put(path, content string) *api.Node {
	f.mu.Lock()
	defer f.mu.Unlock()
	parent, name := f.parent(path)
	n := f.find(path)
	if n == nil {
		n = f.newNode(parent, "file", crypto.NewFileMetadata(name, "text/plain", int64(len(content)), 1700000000000, ""))
	}
	f.setContent(n, []byte(content))
	return n
}

func (f *fakeServer) setContent(n *api.Node, content []byte) {
	key, contentKey, id := f.nodeKey(*n), crypto.NewKey(), crypto.NewID()
	var records [][]byte
	m := must(crypto.EncryptStream(contentKey, id, crypto.MinChunkSize, bytes.NewReader(content), func(_ uint32, r []byte) error {
		records = append(records, r)
		return nil
	}))
	f.contents[id] = records
	n.Content = &api.Content{
		ID: id, ChunkSize: m.ChunkSize, ChunkCount: m.ChunkCount,
		KeyEnvelope:      must(crypto.SealKey(key, crypto.ContentKeyContext(n.ID, id), contentKey)),
		ManifestEnvelope: must(crypto.SealManifest(contentKey, id, m)),
	}
	n.Revision++
}

func (f *fakeServer) newNode(parent *api.Node, kind string, meta *crypto.Metadata) *api.Node {
	n := &api.Node{ID: crypto.NewID(), Kind: kind, Revision: 1}
	if parent != nil {
		n.ParentID = &parent.ID
	}
	key := crypto.NewKey()
	n.KeyEnvelope = must(crypto.SealKey(crypto.NodeWrapKey(f.vault), crypto.NodeKeyContext(f.userID, n.ID), key))
	n.MetaEnvelope = must(crypto.SealMetadata(key, n.ID, meta))
	f.nodes[n.ID] = n
	return n
}

func (f *fakeServer) mkdir(path string) *api.Node {
	f.mu.Lock()
	defer f.mu.Unlock()
	parent, name := f.parent(path)
	return f.newNode(parent, "folder", crypto.NewFolderMetadata(name))
}

func (f *fakeServer) parent(path string) (*api.Node, string) {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return nil, path
	}
	return f.find(path[:i]), path[i+1:]
}

func (f *fakeServer) paths() map[string]*api.Node {
	out := map[string]*api.Node{}
	for _, n := range f.nodes {
		if !f.live(n) {
			continue
		}
		path := f.name(*n)
		for at := n; at.ParentID != nil; {
			at = f.nodes[*at.ParentID]
			path = f.name(*at) + "/" + path
		}
		out[path] = n
	}
	return out
}

func (f *fakeServer) find(path string) *api.Node { return f.paths()[path] }

func (f *fakeServer) move(from, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.find(from)
	parent, name := f.parent(to)
	n.ParentID = nil
	if parent != nil {
		n.ParentID = &parent.ID
	}
	key := f.nodeKey(*n)
	meta := must(crypto.OpenMetadata(key, n.ID, n.MetaEnvelope))
	meta.Name = name
	n.MetaEnvelope = must(crypto.SealMetadata(key, n.ID, meta))
	n.Revision++
}

func (f *fakeServer) trash(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := int64(1)
	f.find(path).TrashedAt = &now
}

// tree lists all live paths; folders end with a slash and files map to their content.
func (f *fakeServer) tree() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for path, n := range f.paths() {
		if n.Kind == "folder" {
			out[path+"/"] = ""
			continue
		}
		key := must(crypto.OpenKey(f.nodeKey(*n), crypto.ContentKeyContext(n.ID, n.Content.ID), n.Content.KeyEnvelope))
		m := must(crypto.OpenManifest(key, n.Content.ID, n.Content.ManifestEnvelope, n.Content.ChunkSize, n.Content.ChunkCount))
		var b bytes.Buffer
		if err := crypto.DecryptStream(key, n.Content.ID, m, func(i uint32) ([]byte, error) { return f.contents[n.Content.ID][i], nil }, &b); err != nil {
			f.t.Fatal(err)
		}
		out[path] = b.String()
	}
	return out
}
