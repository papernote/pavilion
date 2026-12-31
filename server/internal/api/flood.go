package api

import (
	"io"
	"net/http"
	"time"

	"pavilion/server/internal/files"
)

const (
	maxRequests       = 4096
	maxClientRequests = 256
)

// limitRequests bounds the requests in progress, because each one holds memory until its client has read the answer.
func limitRequests(total, perClient int) Middleware {
	all, clients := files.NewSlots(total), files.NewSlots(perClient)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			release, ok := clients.Try(externalIPKey(ClientIP(r)))
			if !ok {
				WriteError(w, r, nil, RateLimited(time.Second))
				return
			}
			defer release()
			if release, ok = all.Try(""); !ok {
				WriteError(w, r, nil, RateLimited(time.Second))
				return
			}
			defer release()
			next.ServeHTTP(w, r)
			if r.ProtoMajor == 2 {
				// Otherwise a client that reads nothing keeps the answer in memory after its slot is free.
				http.NewResponseController(w).Flush()
			}
		})
	}
}

// discardUnread stops HTTP/2 clients from filling the receive window with bodies that no handler reads.
func discardUnread(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := r.Body
		if r.ProtoMajor != 2 || body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		// Closing the body instead could reset the stream before the client has the answer.
		discard := func() { io.Copy(io.Discard, body) }
		if !changesState(r) {
			r.Body = http.NoBody
			go discard()
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
		go discard()
	})
}
