package app

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

const randomTestTime = 4 * time.Second

func (o *owner) readContent(n *api.Node, fetch func(uint32) ([]byte, error)) (string, error) {
	key, err := crypto.OpenKey(o.nodeKey(*n), crypto.ContentKeyContext(n.ID, n.Content.ID), n.Content.KeyEnvelope)
	if err != nil {
		return "", err
	}
	m, err := crypto.OpenManifest(key, n.Content.ID, n.Content.ManifestEnvelope, n.Content.ChunkSize, n.Content.ChunkCount)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = crypto.DecryptStream(key, n.Content.ID, m, fetch, &b)
	return b.String(), err
}

func (f *fakeServer) contentOf(n *api.Node) string {
	return must(f.readContent(n, func(i uint32) ([]byte, error) { return f.contents[n.Content.ID][i], nil }))
}

// TestSyncRandom checks that no version is lost; PAVILION_TEST_SEED repeats one failed case.
func TestSyncRandom(t *testing.T) {
	if fixed := os.Getenv("PAVILION_TEST_SEED"); fixed != "" {
		newRandomSync(t, must(strconv.ParseUint(fixed, 10, 64))).run()
		return
	}
	seed := uint64(time.Now().UnixNano())
	t.Logf("first seed %d", seed)
	for end := time.Now().Add(randomTestTime); time.Now().Before(end) && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) { newRandomSync(t, seed).run() })
	}
}

// randomServer plays the web application; paths start with remote/ except in tree.
type randomServer interface {
	exists(path string) bool
	put(path, content string)
	trash(path string)
	// purge deletes a file without leaving it in the trash.
	purge(path string)
	// versions maps every content on the server, trash included, to its name.
	versions() map[string]string
	tree() map[string]string
	sync(s *syncEnv) output
	// round lets one or both computers synchronize, with faults.
	round()
}

// randomSync is a server and two computers that synchronize the same folder.
type randomSync struct {
	t      *testing.T
	server randomServer
	sides  [2]*syncEnv
	rnd    *rand.Rand
	seed   uint64
	count  int
	// settled dates new files back, because the real client waits for files that were written just now.
	settled bool

	mu sync.Mutex
	// replaced holds versions that the simulated web application overwrote for good.
	replaced map[string]bool
	events   []string
}

func (r *randomSync) log(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, fmt.Sprintf(format, args...))
}

// explain prints everything that led to a failure, with the seed at both ends.
func (r *randomSync) explain() {
	if r == nil || !r.t.Failed() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.t.Logf("events of seed %d:\n%s\nend of seed %d; the reason for the failure is above its events", r.seed, strings.Join(r.events, "\n"), r.seed)
}

func (r *randomSync) content() string {
	r.count++
	return fmt.Sprintf("content %d of %d%s", r.count, r.seed, strings.Repeat("x", r.rnd.IntN(4)))
}

func randomName(rnd *rand.Rand) string {
	return []string{"a", "b", "d/c", "d/e", "f"}[rnd.IntN(5)]
}

func (r *randomSync) act() {
	side, name := r.rnd.IntN(2), randomName(r.rnd)
	s := r.sides[side]
	exists := r.server.exists("remote/" + name)
	kind := r.rnd.IntN(11)
	r.log("action %d on computer %d, %s", kind, side, name)
	switch kind {
	case 0, 1, 2:
		info, _ := os.Stat(s.path("local/" + name))
		content := r.content()
		if r.settled && r.rnd.IntN(25) == 0 {
			content += strings.Repeat("y", chunk)
		}
		s.write("local/"+name, content)
		if r.settled {
			s.setTime(name, time.Now().Add(-2*time.Second))
		}
		switch r.rnd.IntN(3) {
		case 0:
			s.setTime(name, time.Now().Add(time.Duration(r.rnd.IntN(2000)-1000)*time.Hour))
		case 1:
			if info != nil {
				s.setTime(name, info.ModTime())
			}
		}
	case 3:
		s.remove(name)
	case 4:
		mkdirLocal(s.env, "local/d")
		os.Rename(s.path("local/"+name), s.path("local/"+randomName(r.rnd)))
	case 5, 6:
		if exists || !strings.HasPrefix(name, "d/") || r.server.exists("remote/d") {
			r.server.put("remote/"+name, r.content())
		}
	case 7:
		if exists {
			r.server.trash("remote/" + name)
		}
	case 8:
		s.copyLocal("local", "backup")
	case 9:
		if _, err := os.Stat(s.path("backup")); err == nil {
			s.copyLocal("backup", "local")
		}
	case 10:
		if exists {
			r.server.purge("remote/" + name)
		}
	}
}

// versions maps every content that exists anywhere, trash included, to its place.
func (r *randomSync) versions() map[string]string {
	out := r.server.versions()
	for _, s := range r.sides {
		filepath.WalkDir(s.path("local"), func(path string, d fs.DirEntry, err error) error {
			// A killed client leaves temporary files, which are no place where a user would look.
			if err == nil && d.Type().IsRegular() && !strings.HasSuffix(path, ".tmp") {
				out[string(must(os.ReadFile(path)))] = path
			}
			return nil
		})
	}
	return out
}

func (r *randomSync) run() {
	for step := range 12 {
		r.log("step %d", step)
		for range 1 + r.rnd.IntN(3) {
			r.act()
		}
		before := r.versions()
		r.server.round()
		after := r.versions()
		for content, place := range before {
			if _, ok := after[content]; !ok && !r.replaced[content] {
				r.log("lost %.40q from %s", content, place)
				r.t.Fatalf("seed %d, step %d: lost %.40q from %s", r.seed, step, content, place)
			}
		}
	}
	last := map[int]output{}
	for range 4 {
		for i, s := range r.sides {
			last[i] = r.server.sync(s)
		}
	}
	for i, got := range last {
		if got.code != ExitOK {
			r.t.Fatalf("seed %d: the last sync of computer %d failed with %d: %s%s", r.seed, i, got.code, got.out, got.errOut)
		}
		// Two computers may add the same name at once; such duplicates wait for the user.
		if strings.Contains(got.errOut, "shares its name") {
			return
		}
	}
	want := r.server.tree()
	for i, s := range r.sides {
		got := s.tree("local")
		if !maps.Equal(got, want) {
			for path := range want {
				if _, ok := got[path]; !ok || got[path] != want[path] {
					r.log("%s: computer %d has %.40q (exists: %t), the server %.40q", path, i, got[path], ok, want[path])
				}
				delete(got, path)
			}
			r.t.Fatalf("seed %d: computer %d differs from the server; only there: %.40q\nlast runs: %v", r.seed, i, got, last)
		}
	}
}

type fakeRandom struct {
	*randomSync
	f *fakeServer
}

func newRandomSync(t *testing.T, seed uint64) *randomSync {
	s := setupSync(t, map[string]string{"a": "a0", "b": "b0", "d/c": "c0"})
	second := newEnv(t)
	filepath.WalkDir(s.config, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(second.config, must(filepath.Rel(s.config, path)))
		if d.IsDir() {
			return os.MkdirAll(to, 0o700)
		}
		if filepath.Base(filepath.Dir(path)) == "sync" {
			return nil
		}
		return os.WriteFile(to, must(os.ReadFile(path)), 0o600)
	})
	mkdirLocal(second, "local")
	r := &randomSync{
		t: t, sides: [2]*syncEnv{s, {second, s.f}}, rnd: rand.New(rand.NewPCG(seed, 0)), seed: seed, replaced: map[string]bool{},
	}
	r.server = &fakeRandom{r, s.f}
	t.Cleanup(r.explain)
	return r
}

func (x *fakeRandom) exists(path string) bool  { return x.f.find(path) != nil }
func (x *fakeRandom) put(path, content string) { x.f.put(path, content) }
func (x *fakeRandom) trash(path string)        { x.f.trash(path) }
func (x *fakeRandom) purge(path string)        { delete(x.f.nodes, x.f.find(path).ID) }
func (x *fakeRandom) tree() map[string]string  { return x.sides[0].remoteTree() }

func (x *fakeRandom) versions() map[string]string {
	x.f.mu.Lock()
	defer x.f.mu.Unlock()
	out := map[string]string{}
	for _, n := range x.f.nodes {
		if n.Content != nil {
			out[x.f.contentOf(n)] = "remote " + x.f.name(*n)
		}
	}
	return out
}

func (x *fakeRandom) sync(s *syncEnv) output { return s.run(s.args("--allow-mass-delete")...) }

func (x *fakeRandom) round() {
	switch x.rnd.IntN(3) {
	case 0:
		done := make(chan struct{})
		go func() { defer close(done); x.sync(x.sides[1]) }()
		x.sync(x.sides[0])
		<-done
	case 1:
		x.crash(x.sides[x.rnd.IntN(2)])
	case 2:
		x.sync(x.sides[x.rnd.IntN(2)])
	}
}

// crash stops the client at a random request, after some changes in the web application.
func (x *fakeRandom) crash(s *syncEnv) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	left := 3 + x.rnd.IntN(25)
	hit := func(*http.Request) bool {
		if left--; left != 0 {
			return false
		}
		s.copyLocal("config", "crashed")
		cancel()
		return true
	}
	if x.rnd.IntN(2) == 0 {
		x.f.after = hit
	} else {
		x.f.before = func(_ http.ResponseWriter, req *http.Request) bool {
			if hit(req) {
				stopClient(cancel)
			}
			if n := x.f.find("remote/" + randomName(x.rnd)); n != nil && n.Content != nil && x.rnd.IntN(12) == 0 {
				x.replaced[x.f.contentOf(n)] = true
				x.f.setContent(n, []byte(x.content()))
			}
			return false
		}
	}
	s.runContext(ctx, strings.NewReader(""), s.args("--allow-mass-delete")...)
	x.f.mu.Lock()
	x.f.before, x.f.after = nil, nil
	x.f.mu.Unlock()
	if ctx.Err() != nil {
		s.copyLocal("crashed", "config")
	}
}
