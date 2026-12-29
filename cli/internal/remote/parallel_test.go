package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/store"
)

func TestParallel(t *testing.T) {
	for _, tc := range []struct {
		size, count uint32
		want        int
	}{
		{crypto.MinChunkSize, 100, 4}, {crypto.DefaultChunkSize, 100, 4}, {crypto.DefaultChunkSize, 2, 2},
		{crypto.DefaultChunkSize, 0, 1}, {8 << 20, 100, 2}, {crypto.MaxChunkSize, 100, 1},
	} {
		if got := parallel(4, tc.size, tc.count); got != tc.want {
			t.Errorf("chunks of %d, count %d: %d in flight, want %d", tc.size, tc.count, got, tc.want)
		}
	}
}

func TestReadAheadKeepsOrderAndWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var active, most atomic.Int32
		r := newReadAhead(t.Context(), 40, 3, func(_ context.Context, i uint32) ([]byte, error) {
			n := active.Add(1)
			defer active.Add(-1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			time.Sleep(rand.N(time.Second))
			return []byte{byte(i)}, nil
		})
		defer r.stop()
		for i := range 40 {
			record, err := r.next()
			if err != nil || !bytes.Equal(record, []byte{byte(i)}) {
				t.Fatalf("record %d = %v, %v", i, record, err)
			}
		}
		if most.Load() != 3 {
			t.Fatalf("%d fetches at once, want 3", most.Load())
		}
	})
}

// A goroutine that outlives stop makes synctest fail.
func TestReadAheadStops(t *testing.T) {
	boom := errors.New("boom")
	synctest.Test(t, func(t *testing.T) {
		var started atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		r := newReadAhead(ctx, 40, 3, func(ctx context.Context, i uint32) ([]byte, error) {
			started.Add(1)
			switch i {
			case 0:
				time.Sleep(time.Second)
				return []byte("first"), nil
			case 1:
				return nil, boom
			}
			<-ctx.Done()
			return nil, ctx.Err()
		})
		if record, err := r.next(); err != nil || string(record) != "first" {
			t.Fatalf("an error of a later record came too early: %q, %v", record, err)
		}
		if _, err := r.next(); err != boom {
			t.Fatalf("got %v", err)
		}
		cancel()
		if _, err := r.next(); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
		r.stop()
		if started.Load() > 5 {
			t.Fatalf("%d fetches were started", started.Load())
		}
	})
}

// chunkServer accepts chunks and can refuse some of them.
type chunkServer struct {
	mu           sync.Mutex
	chunks       map[uint32][]byte
	sent         []uint32
	active, most int
	delay        time.Duration
	refuse       func(index uint32) (status int, code string)
}

func (c *chunkServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
	c.mu.Lock()
	c.active++
	c.most = max(c.most, c.active)
	c.mu.Unlock()
	body, readErr := io.ReadAll(r.Body)
	time.Sleep(c.delay)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.active--
	if err != nil || readErr != nil {
		return
	}
	c.sent = append(c.sent, uint32(index))
	if c.refuse != nil {
		if status, code := c.refuse(uint32(index)); status != 0 {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": code}})
			return
		}
	}
	c.chunks[uint32(index)] = body
	w.WriteHeader(http.StatusNoContent)
}

type sender struct {
	*chunkServer
	s *Session
	f *os.File
	j *journal
	u *upload
}

func newSender(t *testing.T, size int) *sender {
	t.Helper()
	home := t.TempDir()
	dir, err := store.Open(filepath.Join(home, "config"))
	if err != nil {
		t.Fatal(err)
	}
	c := &chunkServer{chunks: map[uint32][]byte{}, delay: 5 * time.Millisecond}
	name := filepath.Join(home, "source")
	content := make([]byte, size)
	for i := range content {
		content[i] = byte(i % 251)
	}
	if err := os.WriteFile(name, content, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	h := &uploadHeader{ContentID: crypto.NewID(), NodeID: crypto.NewID(), ChunkSize: crypto.MinChunkSize}
	h.setSource(info)
	count, err := crypto.ChunkCount(uint64(size), h.ChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	out := &sender{c, &Session{Dir: dir}, f, nil, &upload{header: h, contentKey: crypto.NewKey(), count: count}}
	out.reopen(t)
	if err := out.j.start(h); err != nil {
		t.Fatal(err)
	}
	return out
}

// reopen imitates a new process that reads the journal and asks the server what it has.
func (s *sender) reopen(t *testing.T) {
	t.Helper()
	if s.j != nil {
		s.j.close()
	}
	j, err := openJournal(s.s.Dir, journalName("test"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(j.close)
	s.j, s.sent, s.u.received = j, nil, map[uint32]bool{}
	for i := range s.chunks {
		s.u.received[i] = true
	}
}

func (s *sender) send(t *testing.T) (crypto.Manifest, error) {
	t.Helper()
	// Closing the server waits for requests that the client gave up.
	server := httptest.NewServer(s.chunkServer)
	defer server.Close()
	var err error
	if s.s.Client, err = api.New(api.Options{Server: server.URL}); err != nil {
		t.Fatal(err)
	}
	m, err := s.s.sendChunks(t.Context(), s.f, s.j, s.u)
	server.Close()
	if s.most > uploadWorkers {
		t.Fatalf("%d chunks were sent at once", s.most)
	}
	return m, err
}

// verify decrypts what the server holds, which fails when a hash belongs to another record.
func (s *sender) verify(t *testing.T, m crypto.Manifest) {
	t.Helper()
	want, err := os.ReadFile(s.f.Name())
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	fetch := func(i uint32) ([]byte, error) { return s.chunks[i], nil }
	if err := crypto.DecryptStream(s.u.contentKey, s.u.header.ContentID, m, fetch, &got); err != nil || !bytes.Equal(got.Bytes(), want) {
		t.Fatalf("the uploaded content is wrong: %v", err)
	}
}

func TestSendChunksInParallel(t *testing.T) {
	s := newSender(t, 12*crypto.MinChunkSize+7)
	m, err := s.send(t)
	if err != nil {
		t.Fatal(err)
	}
	s.verify(t, m)
	if s.most < 2 {
		t.Fatal("the chunks were sent one after another")
	}
}

func TestSendChunksResumesAfterFailure(t *testing.T) {
	s := newSender(t, 20*crypto.MinChunkSize)
	s.refuse = func(i uint32) (int, string) {
		if i == 9 {
			return 400, "bad_request"
		}
		return 0, ""
	}
	if _, err := s.send(t); !api.IsCode(err, "bad_request") {
		t.Fatalf("got %v", err)
	}
	s.refuse = nil
	s.reopen(t)
	known := map[uint32]bool{}
	for i, hash := range s.j.hashes {
		if known[i] = true; crypto.RecordHash(s.chunks[i]) != hash {
			t.Fatalf("the journal holds a hash of chunk %d that the server never confirmed", i)
		}
	}
	// Workers take the next chunk only after recording the last one.
	if len(known) < 9-uploadWorkers+1 || known[9] {
		t.Fatalf("recorded %v", known)
	}
	// The server lost one record, so its old hash must go.
	lost := uint32(0)
	for lost = range known {
		break
	}
	delete(s.chunks, lost)
	delete(s.u.received, lost)
	m, err := s.send(t)
	if err != nil {
		t.Fatal(err)
	}
	s.verify(t, m)
	if len(s.sent) != 20-len(known)+1 {
		t.Fatalf("sent %v again although %v were recorded", s.sent, known)
	}
	s.reopen(t)
	if s.j.hashes[lost] != crypto.RecordHash(s.chunks[lost]) || len(s.j.hashes) != 20 {
		t.Fatal("the journal is not complete")
	}
}

func TestSendChunksErrors(t *testing.T) {
	s := newSender(t, 8*crypto.MinChunkSize)
	s.refuse = func(uint32) (int, string) { return 404, "not_found" }
	if _, err := s.send(t); !errors.Is(err, errStale) {
		t.Fatalf("got %v", err)
	}
	s.refuse = nil
	if err := os.Truncate(s.f.Name(), 3*crypto.MinChunkSize); err != nil {
		t.Fatal(err)
	}
	if _, err := s.send(t); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.s.sendChunks(ctx, s.f, s.j, s.u); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
