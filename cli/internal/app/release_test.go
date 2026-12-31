package app

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

const (
	repository = "../../.."
	allCorrect = "0 missing, 0 damaged, 0 users miscounted"
)

// installation is a folder with a server in Docker, whose Compose project and volumes are its own.
type installation struct {
	t            *testing.T
	dir, project string
}

var realVolume = regexp.MustCompile(`\bpavilion_(\w+)`)

func newInstallation(t *testing.T, address, image string) *installation {
	i := &installation{t: t, dir: t.TempDir(), project: "pavilion-release-" + crypto.NewID().String()[:8]}
	source := filepath.Join(repository, "deployments/docker")
	for from, to := range map[string]string{"compose.yaml": "compose.yaml", ".env.example": ".env", "config.example.json": "config/config.json"} {
		i.write(to, must(os.ReadFile(filepath.Join(source, from))))
	}
	i.set("PAVILION_PUBLIC_URL", "https://"+address)
	i.set("PAVILION_PUBLISH", address)
	i.set("PAVILION_IMAGE", image)
	// Nothing may run before it is certain that the volumes of a real installation are out of reach.
	if used := i.sh("docker compose config"); !strings.Contains(used, "name: "+i.project+"_db\n") || realVolume.MatchString(used) {
		t.Fatalf("the project name is not used:\n%s", used)
	}
	t.Cleanup(func() {
		i.sh("docker compose down --volumes --remove-orphans")
		if left := i.sh("docker volume ls -q --filter name=" + i.project); left != "" {
			t.Errorf("volumes left behind: %s", left)
		}
	})
	return i
}

func (i *installation) write(name string, content []byte) {
	i.t.Helper()
	path := filepath.Join(i.dir, name)
	if err := cmp.Or(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, content, 0o644)); err != nil {
		i.t.Fatal(err)
	}
}

func (i *installation) read(name string) []byte { return must(os.ReadFile(filepath.Join(i.dir, name))) }

// set changes a line of .env.
func (i *installation) set(name, value string) {
	i.write(".env", regexp.MustCompile(`(?m)^`+name+`=.*$`).ReplaceAll(i.read(".env"), []byte(name+"="+value)))
}

func (i *installation) try(script string) (string, error) {
	script = realVolume.ReplaceAllString(script, i.project+"_$1")
	c := exec.Command("bash", "-euo", "pipefail", "-c", script)
	c.Dir, c.Env = i.dir, append(os.Environ(), "COMPOSE_PROJECT_NAME="+i.project)
	out, err := c.CombinedOutput()
	return string(out), err
}

func (i *installation) sh(script string) string {
	i.t.Helper()
	out, err := i.try(script)
	if err != nil {
		i.t.Fatalf("%s\n%v\n%s", script, err, out)
	}
	return out
}

// steps returns the first commands below a heading, exactly as a page in docs shows them.
func steps(t *testing.T, page, heading string) string {
	t.Helper()
	_, section, ok := strings.Cut(string(must(os.ReadFile(filepath.Join(repository, "docs", page)))), "\n"+heading+"\n")
	_, block, open := strings.Cut(section, "\n```bash\n")
	block, _, closed := strings.Cut(block, "\n```")
	if !ok || !open || !closed {
		t.Fatalf("%s has no commands below %q", page, heading)
	}
	return block
}

type sharedItem struct {
	NodeID       crypto.ID    `json:"node_id"`
	KeyEnvelope  api.Bytes    `json:"key_envelope"`
	MetaEnvelope api.Bytes    `json:"meta_envelope"`
	Content      *api.Content `json:"content"`
}

type receivedShare struct {
	ID       crypto.ID    `json:"id"`
	Envelope api.Bytes    `json:"envelope"`
	Items    []sharedItem `json:"items"`
}

func sum(content []byte) string {
	hash := sha256.Sum256(content)
	return hex.EncodeToString(hash[:])
}

func sums(tree map[string]string) map[string]string {
	out := map[string]string{}
	for name, content := range tree {
		out[name] = sum([]byte(content))
	}
	return out
}

// open downloads and decrypts all files of a share, by name.
func (r receivedShare) open(key crypto.Key, download func(path string) []byte) map[string]string {
	out := map[string]string{}
	for _, item := range r.Items {
		nodeKey := must(crypto.OpenKey(key, crypto.ShareItemContext(r.ID, item.NodeID), item.KeyEnvelope))
		name := must(crypto.OpenMetadata(nodeKey, item.NodeID, item.MetaEnvelope)).Name
		c := item.Content
		if c == nil {
			out[name+"/"] = sum(nil)
			continue
		}
		contentKey := must(crypto.OpenKey(nodeKey, crypto.ContentKeyContext(item.NodeID, c.ID), c.KeyEnvelope))
		manifest := must(crypto.OpenManifest(contentKey, c.ID, c.ManifestEnvelope, c.ChunkSize, c.ChunkCount))
		var plain bytes.Buffer
		fetch := func(index uint32) ([]byte, error) {
			return download(fmt.Sprintf("/shares/%s/nodes/%s/chunks/%d?content=%s", r.ID, item.NodeID, index, c.ID)), nil
		}
		if err := crypto.DecryptStream(contentKey, c.ID, manifest, fetch, &plain); err != nil {
			panic(err)
		}
		out[name] = sum(plain.Bytes())
	}
	return out
}

// publicLink is all that a visitor has.
type publicLink struct {
	id       crypto.ID
	secret   crypto.Key
	password string
	want     map[string]string
}

func (l publicLink) open(s *realServer) map[string]string {
	path, header, key := "/public/shares/"+l.id.String(), http.Header{}, crypto.LinkWrapKey(l.secret)
	context := crypto.LinkContext(l.id)
	if l.password != "" {
		var locked struct{ KDF api.KDF }
		s.call("GET", path, nil, &locked)
		params := crypto.PasswordParams{Memory: locked.KDF.M, Time: locked.KDF.T, Parallelism: locked.KDF.P}
		master := must(crypto.DeriveMaster(l.password, locked.KDF.Salt, params))
		proof := crypto.LinkPasswordProof(l.secret, master)
		var unlocked struct{ Access string }
		s.call("POST", path+"/unlock", map[string]any{"proof": api.Bytes(proof[:])}, &unlocked)
		header.Set("X-Link-Access", unlocked.Access)
		key, context = crypto.LinkPasswordWrapKey(l.secret, master), crypto.LinkPasswordContext(l.id)
	}
	download := func(path string) []byte { return must(s.request("GET", path, nil, header)) }
	var share receivedShare
	if err := json.Unmarshal(download(path), &share); err != nil {
		panic(err)
	}
	return share.open(must(crypto.OpenKey(key, context, share.Envelope)), func(path string) []byte { return download("/public" + path) })
}

// unfinishedUpload has two chunks, of which the server gets only the first one.
type unfinishedUpload struct {
	api.NewUpload
	records [][]byte
	commit  api.Commit
}

// site is what the users see, and what every step has to keep.
type site struct {
	t          *testing.T
	alice, bob *realServer
	cli        *env
	files      map[string]string
	shared     map[string]string
	links      []publicLink
	trashed    crypto.ID
	safe       crypto.ID
	block      crypto.ID
	record     []byte
	upload     unfinishedUpload
}

func (s *site) nodes(query string) []api.Node {
	s.t.Helper()
	var out struct{ Nodes []api.Node }
	s.alice.call("GET", "/nodes"+query, nil, &out)
	return out.Nodes
}

func (s *site) node(name string) api.Node {
	s.t.Helper()
	nodes := s.nodes("?view=all")
	at := slices.IndexFunc(nodes, func(n api.Node) bool { return s.alice.name(n) == name })
	if at < 0 {
		s.t.Fatalf("%s is missing", name)
	}
	return nodes[at]
}

func (s *site) share(key crypto.Key, id crypto.ID, nodes []api.Node, fields map[string]any) {
	s.t.Helper()
	items := []map[string]any{}
	for _, n := range nodes {
		sealed := must(crypto.SealKey(key, crypto.ShareItemContext(id, n.ID), s.alice.nodeKey(n)))
		items = append(items, map[string]any{"node_id": n.ID, "key_envelope": api.Bytes(sealed)})
	}
	body := map[string]any{"id": id, "items": items}
	maps.Copy(body, fields)
	s.alice.call("POST", "/shares", body, nil)
}

func (s *site) link(password string, want map[string]string, nodes ...api.Node) {
	s.t.Helper()
	l, key := publicLink{crypto.NewID(), crypto.NewKey(), password, want}, crypto.NewKey()
	fields := map[string]any{"type": "link"}
	if password == "" {
		fields["envelope"] = api.Bytes(must(crypto.SealKey(crypto.LinkWrapKey(l.secret), crypto.LinkContext(l.id), key)))
	} else {
		kdf := testKDF
		kdf.Salt = crypto.NewPasswordSalt()
		master := must(crypto.DeriveMaster(password, kdf.Salt, crypto.DefaultPasswordParams()))
		proof := crypto.LinkPasswordProof(l.secret, master)
		fields["envelope"] = api.Bytes(must(crypto.SealKey(crypto.LinkPasswordWrapKey(l.secret, master), crypto.LinkPasswordContext(l.id), key)))
		fields["password"] = map[string]any{"kdf": kdf, "proof": api.Bytes(proof[:])}
	}
	s.share(key, l.id, nodes, fields)
	s.links = append(s.links, l)
}

func (s *site) startUpload() {
	const name = "unfinished"
	content := pattern(chunk + 100)
	nodeKey, contentKey, nodeID, contentID := crypto.NewKey(), crypto.NewKey(), crypto.NewID(), crypto.NewID()
	u := unfinishedUpload{}
	size := int64(0)
	manifest := must(crypto.EncryptStream(contentKey, contentID, chunk, strings.NewReader(content), func(_ uint32, record []byte) error {
		u.records, size = append(u.records, bytes.Clone(record)), size+int64(len(record))
		return nil
	}))
	u.NewUpload = api.NewUpload{ContentID: contentID, NodeID: nodeID, ChunkSize: chunk, ChunkCount: manifest.ChunkCount, EncryptedSize: size}
	u.commit = api.Commit{
		RecordsRoot:        manifest.Root[:],
		KeyEnvelope:        must(crypto.SealKey(crypto.NodeWrapKey(s.alice.vault), crypto.NodeKeyContext(s.alice.userID, nodeID), nodeKey)),
		VaultVersion:       s.alice.version,
		MetaEnvelope:       must(crypto.SealMetadata(nodeKey, nodeID, crypto.NewFileMetadata(name, "text/plain", int64(len(content)), 0, ""))),
		ContentKeyEnvelope: must(crypto.SealKey(nodeKey, crypto.ContentKeyContext(nodeID, contentID), contentKey)),
		ManifestEnvelope:   must(crypto.SealManifest(contentKey, contentID, manifest)),
	}
	s.alice.call("POST", "/uploads", u.NewUpload, nil)
	s.alice.call("PUT", fmt.Sprintf("/uploads/%s/chunks/0", contentID), u.records[0], nil)
	s.upload = u
}

// finishUpload sends only what the server does not have yet.
func (s *site) finishUpload() {
	s.t.Helper()
	path := "/uploads/" + s.upload.ContentID.String()
	var state api.Upload
	s.alice.call("GET", path, nil, &state)
	if !slices.Equal(state.Received, []uint32{0}) {
		s.t.Fatalf("received chunks = %v", state.Received)
	}
	s.alice.call("PUT", path+"/chunks/1", s.upload.records[1], nil)
	s.alice.call("POST", path+"/commit", s.upload.commit, nil)
	s.files["unfinished"] = sum([]byte(pattern(chunk + 100)))
}

// create fills a new server as its users would.
func (s *site) create(setupToken string) {
	s.alice.register("alice", setupToken)
	s.alice.call("PATCH", "/admin/settings", map[string]any{"external_api_enabled": true, "registration_open": true}, nil)
	s.bob.register("bob", "")
	s.cli, _ = s.alice.login(s.t, allScopes...)
	s.cli.onSleep = func() { time.Sleep(s.cli.slept[len(s.cli.slept)-1]) }

	tree := map[string]string{"docs/big": pattern(2*chunk + 3), "docs/empty": "", "docs/zażółć.txt": "x"}
	for name, content := range tree {
		s.cli.write(name, content)
	}
	s.cli.ok("upload", "-r", s.cli.path("docs"), "/")
	s.cli.ok("upload", s.cli.write("trashed", "from the trash"), "/")
	s.trashed = s.node("trashed").ID
	s.cli.ok("rm", "/trashed")
	s.files = sums(tree)
	s.files["docs/"] = sum(nil)

	nodes := s.nodes("?view=all")
	s.shared = map[string]string{"docs/": sum(nil)}
	for name, content := range tree {
		s.shared[strings.TrimPrefix(name, "docs/")] = sum([]byte(content))
	}
	key, id := crypto.NewKey(), crypto.NewID()
	envelope := must(crypto.SealKeyTo(s.bob.account.Public(), s.alice.account, crypto.ShareContext(id, s.alice.userID, s.bob.userID), key))
	s.share(key, id, nodes, map[string]any{"type": "user", "recipient_id": s.bob.userID, "envelope": api.Bytes(envelope)})
	s.link("", map[string]string{"big": s.shared["big"]}, s.node("big"))

	s.safe, s.block, s.record = crypto.NewID(), crypto.NewID(), []byte(pattern(1<<20+crypto.RecordOverhead))
	seal := func(size int) api.Bytes {
		return must(crypto.Seal(crypto.NewKey(), crypto.LinkContext(s.safe), make([]byte, size)))
	}
	s.alice.call("POST", "/safes", map[string]any{"id": s.safe, "vault_version": 1, "header": seal(2048), "index_envelope": seal(65536)}, nil)
	s.alice.call("PUT", fmt.Sprintf("/safes/%s/blocks/%s", s.safe, s.block), s.record, nil)
	s.alice.call("PUT", fmt.Sprintf("/safes/%s/index", s.safe), map[string]any{
		"revision": 1, "index_envelope": seal(65536), "add": []crypto.ID{s.block}, "remove": []crypto.ID{},
	}, nil)
	s.startUpload()
}

// verify downloads everything again and compares the SHA-256 of all files.
func (s *site) verify(when string) {
	s.t.Helper()
	if err := s.alice.awaitReady(); err != nil {
		s.t.Fatalf("%s: %v", when, err)
	}
	compare := func(what string, got, want map[string]string) {
		s.t.Helper()
		if !reflect.DeepEqual(got, want) {
			s.t.Fatalf("%s, %s:\ngot  %v\nwant %v", when, what, got, want)
		}
	}
	target := "download-" + crypto.NewID().String()
	mkdirLocal(s.cli, target)
	for _, entry := range s.nodes("?parent=root") {
		s.cli.ok("download", "-r", "/"+s.alice.name(entry), s.cli.path(target))
	}
	compare("own files", sums(s.cli.tree(target)), s.files)

	trash := s.nodes("?view=trash")
	if len(trash) != 1 || trash[0].ID != s.trashed || s.alice.name(trash[0]) != "trashed" {
		s.t.Fatalf("%s: trash = %v", when, trash)
	}

	var incoming struct{ Shares []receivedShare }
	s.bob.call("GET", "/shares/incoming", nil, &incoming)
	if len(incoming.Shares) != 1 {
		s.t.Fatalf("%s: incoming shares = %v", when, incoming.Shares)
	}
	var share receivedShare
	s.bob.call("GET", "/shares/"+incoming.Shares[0].ID.String(), nil, &share)
	scope := crypto.ShareContext(share.ID, s.alice.userID, s.bob.userID)
	key := must(crypto.OpenKeyFrom(s.bob.account, s.alice.account.Public(), scope, share.Envelope))
	compare("shared with a person", share.open(key, func(path string) []byte { return must(s.bob.request("GET", path, nil, nil)) }), s.shared)

	visitor := &realServer{t: s.t, url: s.alice.url, client: newBrowser(s.alice.ca)}
	for _, l := range s.links {
		compare("public link", l.open(visitor), l.want)
	}

	var block []byte
	s.alice.call("GET", fmt.Sprintf("/safes/%s/blocks/%s", s.safe, s.block), nil, &block)
	if !bytes.Equal(block, s.record) {
		s.t.Fatalf("%s: the vault changed", when)
	}
	s.t.Logf("%s: %d files, trash, shares, links and vault are unchanged", when, len(s.files))
}

func (i *installation) check(want ...string) {
	i.t.Helper()
	out, _ := i.try(steps(i.t, "backup.md", "## Check your data"))
	for _, text := range want {
		if !strings.Contains(out, text) {
			i.t.Fatalf("check does not say %q:\n%s", text, out)
		}
	}
}

// TestRelease updates, backs up, restores and goes back with the commands from docs; make test-release runs it.
func TestRelease(t *testing.T) {
	oldImage, newImage := os.Getenv("PAVILION_TEST_OLD_IMAGE"), os.Getenv("PAVILION_TEST_NEW_IMAGE")
	if oldImage == "" || newImage == "" {
		t.Skip("needs Docker and two images")
	}
	address := freeAddress()
	server := newInstallation(t, address, oldImage)
	server.sh(steps(t, "install.md", "## 3. Create a certificate"))
	server.sh(steps(t, "install.md", "## 4. Start Pavilion"))
	server.sh(steps(t, "cli.md", "### Test certificate"))

	browser := func() *realServer {
		ca := filepath.Join(server.dir, "cert.pem")
		return &realServer{t: t, url: "https://" + address, ca: ca, client: newBrowser(ca), owner: newOwner()}
	}
	s := &site{t: t, alice: browser(), bob: browser()}
	if err := s.alice.awaitReady(); err != nil {
		t.Fatal(err)
	}
	logs := server.sh(steps(t, "install.md", "## 5. Create the first account"))
	token := regexp.MustCompile(`(?m)\|     (\S+)$`).FindStringSubmatch(logs)
	if token == nil {
		t.Fatalf("no setup token:\n%s", logs)
	}
	s.create(token[1])
	s.verify("old version")
	server.check(allCorrect, "0 unreferenced")
	server.sh(steps(t, "backup.md", "## Make a full backup"))
	beforeUpdate, filesBefore, uploadBefore := server.read("pavilion-backup.tar.gz"), maps.Clone(s.files), s.upload

	server.set("PAVILION_IMAGE", newImage)
	// An image that was built here cannot be pulled.
	server.sh(strings.Replace(steps(t, "updating.md", "## Update the server"), "docker compose pull\n", "", 1))
	s.verify("after the update")
	server.check(allCorrect, "0 unreferenced")
	var expired struct{ Items int64 }
	s.alice.call("GET", "/trash/cleanup?days=1", nil, &expired)
	if expired.Items != 0 {
		t.Fatalf("%d items would be deleted right after the update", expired.Items)
	}
	s.finishUpload()
	s.link("eight ch", map[string]string{"zażółć.txt": s.shared["zażółć.txt"]}, s.node("zażółć.txt"))
	s.verify("after finishing the upload")
	server.check(allCorrect, "0 unreferenced")

	server.sh(steps(t, "backup.md", "## Make a full backup"))
	server.sh("docker compose stop")
	fresh := newInstallation(t, address, newImage)
	for _, name := range []string{".env", "compose.yaml", "config/config.json", "pavilion-backup.tar.gz"} {
		fresh.write(name, server.read(name))
	}
	fresh.sh(steps(t, "backup.md", "## Restore a full backup"))
	s.verify("full backup on an empty installation")
	fresh.check(allCorrect, "0 unreferenced")
	fresh.sh("docker compose down")
	server.sh("docker compose up -d")
	s.verify("the first server again")

	var backups struct{ Backups []struct{ Name string } }
	s.cli.ok("upload", s.cli.write("deleted later", "x"), "/")
	s.alice.call("POST", "/admin/backups", map[string]any{}, &backups)
	if !slices.ContainsFunc(backups.Backups, func(b struct{ Name string }) bool { return strings.Contains(b.Name, "pre-migration") }) {
		t.Fatalf("the update saved no copy of the database: %v", backups)
	}
	latest := slices.MaxFunc(backups.Backups, func(a, b struct{ Name string }) int { return cmp.Compare(a.Name, b.Name) }).Name
	s.cli.ok("upload", s.cli.write("added later", "x"), "/")
	s.cli.ok("rm", "--permanent", "--yes", "/deleted later")
	server.sh(steps(t, "backup.md", "## Database backups"))
	if len(server.read("database-backups/"+latest)) == 0 {
		t.Fatal("the copied database backup is empty")
	}
	server.sh(strings.Replace(steps(t, "backup.md", "### Restore the database only"), "FILE.db", latest, 1))
	if err := s.alice.awaitReady(); err != nil {
		t.Fatal(err)
	}
	server.check("1 missing, 0 damaged, 0 users miscounted", "1 unreferenced")
	if kept := server.sh("docker run --rm -v pavilion_db:/db alpine:3.25 ls /db"); !strings.Contains(kept, "before-restore") {
		t.Fatalf("the previous database is gone: %s", kept)
	}
	// Only the entry came back, so its download fails until it is deleted.
	s.cli.expect(ExitNotFound, "download", "/deleted later", s.cli.path("lost"))
	s.cli.ok("rm", "--permanent", "--yes", "/deleted later")
	s.verify("database only")
	server.check(allCorrect, "1 unreferenced")

	server.set("PAVILION_IMAGE", oldImage)
	server.sh("docker compose stop")
	refused, err := server.try("timeout 30 docker compose run --rm pavilion")
	if err == nil || !strings.Contains(refused, "newer") {
		t.Fatalf("the old version did not refuse the newer database: %v\n%s", err, refused)
	}
	server.write("pavilion-backup.tar.gz", beforeUpdate)
	server.sh(steps(t, "backup.md", "## Restore a full backup"))
	s.files, s.upload, s.links = filesBefore, uploadBefore, s.links[:1]
	s.verify("back on the old version")
	server.check(allCorrect, "0 unreferenced")
	s.finishUpload()
	s.verify("the upload on the old version")
}
