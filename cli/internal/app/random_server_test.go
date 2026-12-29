package app

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

// TestSyncRandomServer kills the real programs at random; PAVILION_TEST_REAL_TIME=5m runs longer and needs a higher -timeout.
func TestSyncRandomServer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the server")
	}
	duration, servers := randomTestTime, 1
	if long := os.Getenv("PAVILION_TEST_REAL_TIME"); long != "" {
		duration, servers = must(time.ParseDuration(long)), 4
	}
	first := uint64(time.Now().UnixNano())
	if fixed := os.Getenv("PAVILION_TEST_SEED"); fixed != "" {
		first = must(strconv.ParseUint(fixed, 10, 64))
	}
	t.Logf("first seed %d", first)
	server, client := build(t, serverPackage), build(t, "pavilion/cli/cmd/pavilion")
	var total randomTotals
	t.Run("servers", func(t *testing.T) {
		for i := range servers {
			seed := first + uint64(i)*1_000_000
			t.Run(fmt.Sprint("from ", seed), func(t *testing.T) {
				t.Parallel()
				x := newRealRandom(t, server, client, &total)
				// A restart would refill the limits, so these servers run without.
				if x.limits = i%4 == 3; x.limits {
					x.exhaustLimits()
				}
				for end := time.Now().Add(duration); time.Now().Before(end); seed++ {
					x.reset(seed)
					x.run()
					total.cases.Add(1)
				}
			})
		}
	})
	t.Logf("%d cases, %d rounds, %d clients killed, %d servers killed, %d requests limited, %d edits during a sync",
		total.cases.Load(), total.rounds.Load(), total.crashes.Load(), total.restarts.Load(), total.limited.Load(), total.edits.Load())
}

// editEvery is the average number of requests between two edits in the web application.
const editEvery = 6

type randomTotals struct {
	cases, rounds, crashes, restarts, limited, edits atomic.Int64
}

// realRandom drives one server and two computers for many cases.
type realRandom struct {
	*randomSync
	*realServer
	t       *testing.T
	client  string
	envs    [2]*env
	proxies [2]*faultProxy
	total   *randomTotals
	limits  bool
	// server guards the process; restarts wait for each other.
	server sync.Mutex
}

func newRealRandom(t *testing.T, server, client string, total *randomTotals) *realRandom {
	x := &realRandom{t: t, realServer: startRealServer(t, server), client: client, total: total}
	t.Cleanup(func() { x.explain() })
	x.enableAPI(true)
	for i := range x.envs {
		p := newFaultProxy(t, x.realServer, total)
		ca := filepath.Join(t.TempDir(), "proxy.pem")
		block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.Certificate().Raw})
		if err := os.WriteFile(ca, block, 0o600); err != nil {
			t.Fatal(err)
		}
		x.proxies[i] = p
		x.envs[i], _ = x.loginAt(t, p.URL, ca, allScopes...)
	}
	return x
}

// reset starts a new case with empty folders and an empty trash.
func (x *realRandom) reset(seed uint64) {
	r := &randomSync{t: x.t, rnd: rand.New(rand.NewPCG(seed, 0)), seed: seed, server: x, settled: true, replaced: map[string]bool{}}
	for i, e := range x.envs {
		for _, dir := range []string{e.path("local"), e.path("backup"), filepath.Join(e.config, "sync"), filepath.Join(e.config, "uploads")} {
			if err := os.RemoveAll(dir); err != nil {
				x.t.Fatal(err)
			}
		}
		mkdirLocal(e, "local")
		r.sides[i] = &syncEnv{env: e}
	}
	x.randomSync = r
	var open struct{ Uploads []api.Upload }
	x.call("GET", "/uploads", nil, &open)
	for _, u := range open.Uploads {
		x.call("DELETE", "/uploads/"+u.ContentID.String(), nil, nil)
	}
	if x.exists("remote") {
		x.trash("remote")
	}
	x.call("POST", "/trash/empty", map[string]int64{"before": time.Now().UnixMilli()}, nil)
	x.newFolder("remote")
	for name, content := range map[string]string{"a": "a0", "b": "b0", "d/c": "c0"} {
		r.sides[0].write("local/"+name, content)
		r.sides[0].setTime(name, time.Now().Add(-2*time.Second))
	}
	if got := x.sync(r.sides[0]); got.code != ExitOK {
		x.t.Fatalf("seed %d: the first sync failed: %s%s", seed, got.out, got.errOut)
	}
}

func (x *realRandom) newFolder(name string) *api.Node {
	id, key := crypto.NewID(), crypto.NewKey()
	var out api.Node
	x.call("POST", "/nodes", api.NewFolder{
		ID: id, VaultVersion: x.version,
		KeyEnvelope:  must(crypto.SealKey(crypto.NodeWrapKey(x.vault), crypto.NodeKeyContext(x.userID, id), key)),
		MetaEnvelope: must(crypto.SealMetadata(key, id, crypto.NewFolderMetadata(name))),
	}, &out)
	return &out
}

func (x *realRandom) livePaths() (map[string]*api.Node, error) {
	var list struct{ Nodes []*api.Node }
	if err := x.try("GET", "/nodes?view=all", nil, &list); err != nil {
		return nil, err
	}
	byID := map[crypto.ID]*api.Node{}
	for _, n := range list.Nodes {
		byID[n.ID] = n
	}
	out := map[string]*api.Node{}
	for _, n := range list.Nodes {
		path := x.name(*n)
		for at := n; at.ParentID != nil; {
			if at = byID[*at.ParentID]; at == nil {
				return nil, fmt.Errorf("the parent of %s is not listed", path)
			}
			path = x.name(*at) + "/" + path
		}
		out[path] = n
	}
	return out, nil
}

func (x *realRandom) paths() map[string]*api.Node {
	x.t.Helper()
	out, err := x.livePaths()
	if err != nil {
		x.t.Fatal(err)
	}
	return out
}

func (x *realRandom) exists(path string) bool { return x.paths()[path] != nil }

func (x *realRandom) trash(path string) {
	x.call("POST", "/nodes/"+x.paths()[path].ID.String()+"/trash", nil, nil)
}

func (x *realRandom) purge(path string) {
	id := x.paths()[path].ID.String()
	x.call("POST", "/nodes/"+id+"/trash", nil, nil)
	x.call("DELETE", "/nodes/"+id, nil, nil)
}

func (x *realRandom) put(path, content string) {
	x.t.Helper()
	paths := x.paths()
	i := strings.LastIndex(path, "/")
	if err := x.store(paths[path], &paths[path[:i]].ID, path[i+1:], content); err != nil {
		x.t.Fatal(err)
	}
}

// store uploads like the web application; it replaces old for good unless that is nil.
func (x *realRandom) store(old *api.Node, parent *crypto.ID, name, content string) error {
	id, key, contentID, contentKey := crypto.NewID(), crypto.NewKey(), crypto.NewID(), crypto.NewKey()
	var in api.Commit
	if old != nil {
		id, key, parent, in.Revision = old.ID, x.nodeKey(*old), old.ParentID, old.Revision
	} else {
		in.VaultVersion = x.version
		in.KeyEnvelope = must(crypto.SealKey(crypto.NodeWrapKey(x.vault), crypto.NodeKeyContext(x.userID, id), key))
	}
	var records [][]byte
	size := int64(0)
	m := must(crypto.EncryptStream(contentKey, contentID, crypto.DefaultChunkSize, strings.NewReader(content), func(_ uint32, r []byte) error {
		records, size = append(records, r), size+int64(len(r))
		return nil
	}))
	in.RecordsRoot = m.Root[:]
	in.ContentKeyEnvelope = must(crypto.SealKey(key, crypto.ContentKeyContext(id, contentID), contentKey))
	in.ManifestEnvelope = must(crypto.SealManifest(contentKey, contentID, m))
	in.MetaEnvelope = must(crypto.SealMetadata(key, id, crypto.NewFileMetadata(name, "text/plain", int64(len(content)), time.Now().UnixMilli(), "")))
	err := x.try("POST", "/uploads", api.NewUpload{
		ContentID: contentID, NodeID: id, ParentID: parent, ChunkSize: m.ChunkSize, ChunkCount: m.ChunkCount, EncryptedSize: size,
	}, nil)
	for i, record := range records {
		if err == nil {
			err = x.try("PUT", fmt.Sprintf("/uploads/%s/chunks/%d", contentID, i), record, nil)
		}
	}
	if err != nil {
		return err
	}
	return x.try("POST", "/uploads/"+contentID.String()+"/commit", in, nil)
}

func (x *realRandom) download(n *api.Node) (string, error) {
	return x.readContent(n, func(i uint32) ([]byte, error) {
		var record []byte
		err := x.try("GET", fmt.Sprintf("/nodes/%s/content/%s/chunks/%d", n.ID, n.Content.ID, i), nil, &record)
		return record, err
	})
}

// versions downloads and decrypts every file on the server, also those inside trashed folders.
func (x *realRandom) versions() map[string]string {
	x.t.Helper()
	var all struct{ Nodes []struct{ ID crypto.ID } }
	x.call("GET", "/vault/keys", nil, &all)
	out := map[string]string{}
	for _, each := range all.Nodes {
		var n api.Node
		x.call("GET", "/nodes/"+each.ID.String(), nil, &n)
		if n.Content == nil {
			continue
		}
		content, err := x.download(&n)
		if err != nil {
			x.t.Fatalf("seed %d: %s cannot be downloaded: %v", x.seed, x.name(n), err)
		}
		out[content] = "remote " + x.name(n)
	}
	return out
}

func (x *realRandom) tree() map[string]string {
	x.t.Helper()
	out := map[string]string{}
	for path, n := range x.paths() {
		rest, ok := strings.CutPrefix(path, "remote/")
		if !ok {
			continue
		}
		if n.Content == nil {
			out[rest+"/"] = ""
			continue
		}
		content, err := x.download(n)
		if err != nil {
			x.t.Fatal(err)
		}
		out[rest] = content
	}
	return out
}

func (x *realRandom) sync(s *syncEnv) output {
	c := x.command(s)
	if err := c.start(); err != nil {
		x.t.Fatal(err)
	}
	return c.wait()
}

// clientProcess is a run of the real client that may be killed from any goroutine.
type clientProcess struct {
	mu          sync.Mutex
	cmd         *exec.Cmd
	out, errOut bytes.Buffer
}

func (x *realRandom) command(s *syncEnv) *clientProcess {
	c := &clientProcess{cmd: exec.Command(x.client, s.args("--allow-mass-delete")...)}
	c.cmd.Env = append(os.Environ(), "PAVILION_CONFIG_DIR="+s.config)
	c.cmd.Stdout, c.cmd.Stderr = &c.out, &c.errOut
	return c
}

func (c *clientProcess) start() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cmd.Start()
}

func (c *clientProcess) kill() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cmd.Process.Kill()
}

func (c *clientProcess) wait() output {
	c.cmd.Wait()
	return output{c.cmd.ProcessState.ExitCode(), c.out.String(), c.errOut.String()}
}

func (x *realRandom) restart() {
	x.server.Lock()
	defer x.server.Unlock()
	x.stop()
	if err := x.start(); err != nil {
		x.t.Errorf("restarting the server: %v", err)
	}
	x.total.restarts.Add(1)
	x.log("the server was killed and started again")
}

func (x *realRandom) round() {
	x.total.rounds.Add(1)
	sides := []int{x.rnd.IntN(2)}
	if x.rnd.IntN(2) == 0 {
		sides = []int{0, 1}
	}
	restartBy := -1
	if !x.limits && x.rnd.IntN(4) == 0 {
		restartBy = sides[0]
	}
	var wait sync.WaitGroup
	for _, i := range sides {
		c, p := x.command(x.sides[i]), x.proxies[i]
		var timers []*time.Timer
		p.reset()
		// add places a fault before or after the effect of a random request, or at a random time.
		add := func(what string, do func()) {
			at, when := 1+x.rnd.IntN(20), x.rnd.IntN(3)
			if when == 2 {
				at *= 5
				timers = append(timers, time.AfterFunc(time.Duration(at)*time.Millisecond, func() { p.track(do) }))
			} else {
				p.faults[at] = fault{after: when == 1, do: do}
			}
			x.log("computer %d: %s, mode %d at %d", i, what, when, at)
		}
		if err := c.start(); err != nil {
			x.t.Fatal(err)
		}
		p.mu.Lock()
		if x.rnd.IntN(2) == 0 {
			p.edit = x.editor(rand.New(rand.NewPCG(x.rnd.Uint64(), 0)))
		}
		if i == restartBy {
			add("kill the server", x.restart)
		}
		if x.rnd.IntN(2) == 0 {
			add("kill the client", c.kill)
		}
		p.mu.Unlock()
		wait.Go(func() {
			got := c.wait()
			for _, timer := range timers {
				timer.Stop()
			}
			if got.code == -1 {
				x.total.crashes.Add(1)
			}
			x.log("computer %d: exit code %d\n%s%s", i, got.code, got.out, got.errOut)
		})
	}
	wait.Wait()
	for _, p := range x.proxies {
		p.settle()
		p.reset()
	}
}

// editor returns a function that sometimes replaces a remote file, as another device would do during a sync.
func (x *realRandom) editor(rnd *rand.Rand) func() {
	var mu sync.Mutex
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if rnd.IntN(editEvery) != 0 {
			return
		}
		name := "remote/" + randomName(rnd)
		// The server may be down at any point here, which only means that there is no edit.
		paths, err := x.livePaths()
		if err != nil || paths[name] == nil || paths[name].Content == nil {
			return
		}
		old, err := x.download(paths[name])
		if err != nil {
			return
		}
		err = x.store(paths[name], nil, filepath.Base(name), fmt.Sprintf("web edit %d of %d", x.total.edits.Add(1), x.seed))
		x.log("web edit of %s, which held %.40q: %v", name, old, err)
		// A refused edit says nothing about an earlier one of the other computer's editor that replaced the same content.
		if _, refused := err.(*api.Error); !refused {
			x.mu.Lock()
			x.replaced[old] = true
			x.mu.Unlock()
		}
	}
}

// exhaustLimits keeps the node change limit and the list slots of the user busy.
func (x *realRandom) exhaustLimits() {
	done := make(chan struct{})
	var wait sync.WaitGroup
	loop := func(do func()) {
		wait.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					do()
				}
			}
		})
	}
	for i := range 3 {
		n := x.newFolder(fmt.Sprint("busy", i))
		path := "/nodes/" + n.ID.String()
		loop(func() {
			body, err := x.request("PATCH", path, must(json.Marshal(map[string]any{"revision": n.Revision, "starred": !n.Starred})), nil)
			if err == nil {
				err = json.Unmarshal(body, n)
			}
			if err != nil {
				time.Sleep(50 * time.Millisecond)
			}
		})
		loop(func() { x.request("GET", "/nodes?view=all", nil, nil) })
	}
	x.t.Cleanup(func() {
		close(done)
		wait.Wait()
	})
}

type fault struct {
	after bool
	do    func()
}

// faultProxy passes requests of one client on and runs a fault at chosen ones, whose answer never arrives.
type faultProxy struct {
	*httptest.Server
	forward *httputil.ReverseProxy

	mu     sync.Mutex
	count  int
	active int
	faults map[int]fault
	edit   func()
}

func newFaultProxy(t *testing.T, s *realServer, total *randomTotals) *faultProxy {
	target := must(url.Parse(s.url))
	quiet := log.New(io.Discard, "", 0)
	p := &faultProxy{faults: map[int]fault{}, forward: &httputil.ReverseProxy{
		Transport: s.client.Transport,
		Rewrite:   func(r *httputil.ProxyRequest) { r.SetURL(target) },
		ErrorLog:  quiet,
		ModifyResponse: func(r *http.Response) error {
			if r.StatusCode == http.StatusTooManyRequests {
				total.limited.Add(1)
			}
			return nil
		},
		// The client must see a broken connection, as without the proxy.
		ErrorHandler: func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) },
	}}
	p.Server = httptest.NewUnstartedServer(p)
	p.Config.ErrorLog = quiet
	p.StartTLS()
	t.Cleanup(p.Close)
	return p
}

func (p *faultProxy) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count, p.faults, p.edit = 0, map[int]fault{}, nil
}

// track lets settle wait for do.
func (p *faultProxy) track(do func()) {
	p.mu.Lock()
	p.active++
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.active--
		p.mu.Unlock()
	}()
	do()
}

// settle waits until requests that a killed client left behind are done.
func (p *faultProxy) settle() {
	for quiet := 0; quiet < 5; quiet++ {
		time.Sleep(5 * time.Millisecond)
		p.mu.Lock()
		if p.active > 0 {
			quiet = 0
		}
		p.mu.Unlock()
	}
}

func (p *faultProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.track(func() {
		// Requests of a killed client run to their end here, so that settle can wait for their effect.
		ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
		defer cancel()
		r = r.WithContext(ctx)
		p.mu.Lock()
		p.count++
		f, hit := p.faults[p.count]
		edit := p.edit
		p.mu.Unlock()
		if edit != nil {
			edit()
		}
		if !hit {
			p.forward.ServeHTTP(w, r)
			return
		}
		if f.after {
			func() {
				defer func() { recover() }()
				p.forward.ServeHTTP(httptest.NewRecorder(), r)
			}()
		}
		f.do()
		panic(http.ErrAbortHandler)
	})
}
