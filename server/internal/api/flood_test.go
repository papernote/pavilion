package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pavilion/server/internal/files"
)

func TestRequestLimits(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	h := limitRequests(2, 1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			started <- struct{}{}
			<-finish
		}
	}))
	do := func(ip, path string) int {
		r, w := httptest.NewRequest("GET", path, nil), httptest.NewRecorder()
		r.RemoteAddr = ip + ":1"
		h.ServeHTTP(w, r)
		return w.Code
	}
	done := make(chan int)
	go func() { done <- do("192.0.2.1", "/wait") }()
	<-started
	if a, b := do("192.0.2.1", "/"), do("192.0.2.2", "/"); a != 429 || b != 200 {
		t.Errorf("same client = %d, other client = %d", a, b)
	}
	go func() { done <- do("192.0.2.2", "/wait") }()
	<-started
	if code := do("192.0.2.3", "/"); code != 429 {
		t.Errorf("above the total = %d", code)
	}
	close(finish)
	<-done
	<-done
	if code := do("192.0.2.1", "/"); code != 200 {
		t.Errorf("after the others = %d", code)
	}
}

func TestUnreadBodiesAreDiscarded(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		finish := make(chan struct{})
		srv := httptest.NewUnstartedServer(discardUnread(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if method == "GET" {
				<-finish
			}
			w.WriteHeader(http.StatusTeapot)
		})))
		srv.EnableHTTP2 = true
		srv.StartTLS()
		// Larger than the default window of 1 MiB, so it arrives only when someone reads it.
		read := make(chan struct{})
		body := io.MultiReader(bytes.NewReader(make([]byte, 4<<20)), eofFunc(sync.OnceFunc(func() { close(read) })))
		r, _ := http.NewRequest(method, srv.URL, body)
		answer := make(chan int, 1)
		go func() {
			resp, err := srv.Client().Do(r)
			if err != nil {
				t.Errorf("%s: %v", method, err)
				answer <- 0
				return
			}
			resp.Body.Close()
			answer <- resp.StatusCode
		}()
		if method == "GET" {
			select {
			case <-read:
			case <-time.After(5 * time.Second):
				t.Fatal("the body was not read")
			}
		}
		close(finish)
		if code := <-answer; code != http.StatusTeapot {
			t.Errorf("%s = %d", method, code)
		}
		srv.Close()
	}
}

func TestLargeBodiesWait(t *testing.T) {
	slots := files.NewSlots(1)
	hold := func(ctx context.Context, size int) (func(), bool, error) {
		r := httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(strings.Repeat("x", size)))
		r.Header.Set("Content-Type", "application/json")
		return holdBody(r, slots, "u")
	}
	release, held, err := hold(t.Context(), smallMemory+1)
	if err != nil || !held {
		t.Fatal(held, err)
	}
	if _, held, err := hold(t.Context(), smallMemory); err != nil || !held {
		t.Errorf("small body waited: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, _, err := hold(ctx, smallMemory+1); err == nil {
		t.Error("a second large body did not wait")
	}
	release()
	if _, held, err := hold(t.Context(), smallMemory+1); err != nil || !held {
		t.Errorf("the slot was lost: %v", err)
	}
}

func TestListsMoveToFilesWhenMemoryIsFull(t *testing.T) {
	s := newSpooler(t.TempDir(), maxSpoolBytes)
	s.memory.reserve(maxListMemory, maxListMemory)
	want := strings.Repeat("x", smallMemory*2)
	w := httptest.NewRecorder()
	stored := false
	err := s.send(writerFunc{w, func() { stored = s.used > 0 }}, httptest.NewRequest("GET", "/", nil), "u", func(_ context.Context, out io.Writer) error {
		_, err := io.WriteString(out, want)
		return err
	})
	if err != nil || !stored || w.Body.String() != want {
		t.Errorf("err=%v stored=%v length=%d", err, stored, w.Body.Len())
	}
	if s.used != 0 || s.memory.used.Load() != maxListMemory {
		t.Errorf("left behind: %d on disk, %d in memory", s.used, s.memory.used.Load())
	}
}

type writerFunc struct {
	http.ResponseWriter
	before func()
}

func (w writerFunc) Write(p []byte) (int, error) { w.before(); return w.ResponseWriter.Write(p) }

type eofFunc func()

func (f eofFunc) Read([]byte) (int, error) { f(); return 0, io.EOF }
