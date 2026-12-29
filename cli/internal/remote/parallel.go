package remote

import (
	"context"
	"sync"
)

const (
	uploadWorkers  = 4
	downloadWindow = 3
	// maxInFlight limits the chunks held at once, so files with very large chunks are sent one at a time.
	maxInFlight = 16 << 20
)

// parallel returns how many chunks may be in flight, at most limit.
func parallel(limit int, chunkSize, count uint32) int {
	return max(1, min(limit, maxInFlight/int(chunkSize), int(count)))
}

type fetched struct {
	record []byte
	err    error
}

// readAhead fetches records before they are needed; next returns them in order and must not be called concurrently.
type readAhead struct {
	ctx     context.Context
	cancel  context.CancelFunc
	fetch   func(ctx context.Context, index uint32) ([]byte, error)
	count   uint32
	window  int
	started uint32
	pending []chan fetched
	running sync.WaitGroup
}

func newReadAhead(ctx context.Context, count uint32, window int, fetch func(context.Context, uint32) ([]byte, error)) *readAhead {
	r := &readAhead{fetch: fetch, count: count, window: window}
	r.ctx, r.cancel = context.WithCancel(ctx)
	return r
}

func (r *readAhead) next() ([]byte, error) {
	for r.started < r.count && len(r.pending) < r.window {
		index, result := r.started, make(chan fetched, 1)
		r.started++
		r.pending = append(r.pending, result)
		r.running.Go(func() {
			record, err := r.fetch(r.ctx, index)
			result <- fetched{record, err}
		})
	}
	first := <-r.pending[0]
	r.pending = r.pending[1:]
	return first.record, first.err
}

// stop cancels the remaining fetches and waits for them.
func (r *readAhead) stop() {
	r.cancel()
	r.running.Wait()
}
