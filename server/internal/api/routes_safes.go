package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"time"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
	"pavilion/server/internal/encryption"
	"pavilion/server/internal/files"
	"pavilion/server/internal/safes"
)

const (
	safesPath = "/safes"

	// safeBodyLimit fits an index of 16 MiB in base64 together with its lists of blocks.
	safeBodyLimit = 28 << 20
	// safeMemory bounds what all large indexes take while they are read or sent.
	safeMemory = 256 << 20
	// safeCopies is how often the size of an index is in memory while a request handles it.
	safeCopies = 3
	// userSmallIndexes applies to indexes that need no reservation.
	userSmallIndexes = 4
	safeIndexTime    = 30 * time.Second
	safeMinSpeed     = 64 << 10 // bytes per second
)

type safeHeaderView struct {
	ID     string `json:"id"`
	Header Bytes  `json:"header"`
}

type safeView struct {
	ID       string `json:"id"`
	Header   Bytes  `json:"header"`
	Revision int64  `json:"revision"`
	Index    Bytes  `json:"index_envelope,omitempty"`
}

type safeHandlers struct {
	safes    *safes.Service
	auth     *auth.Service
	settings *admin.SettingsStore
	slots    *files.Slots
	small    *files.Slots
	memory   *memoryBudget
}

// registerSafes has no external routes, so API tokens and the CLI never reach a safe.
func registerSafes(rt *Router, d *Deps, service *auth.Service) {
	h := safeHandlers{safes.NewService(d.DB, d.Store, d.Log), service, d.Settings, files.NewSlots(1), files.NewSlots(userSmallIndexes), &memoryBudget{}}
	device, slow, changes := rt.Internal.With(RequireDevice), AllowSlowTransfer(chunkTransferLimit), limitNodeChanges()
	device.Handle("GET", safesPath, domain(h.list))
	device.Handle("GET", safesPath+"/{id}", domain(h.get))
	device.With(slow).Handle("GET", safesPath+"/{id}/blocks/{block}", domain(h.block))
	device.With(slow).Handle("PUT", safesPath+"/{id}/blocks/{block}", domain(h.putBlock))
	change := device.With(changes)
	change.Handle("POST", safesPath, domain(h.create))
	change.Handle("PUT", safesPath+"/{id}/header", domain(h.replaceHeader))
	change.Handle("PUT", safesPath+"/{id}/index", domain(h.saveIndex))
	change.Handle("POST", safesPath+"/{id}/discard", domain(h.discard))
	change.With(AllowSlowTransfer(diskWorkLimit)).Handle("POST", safesPath+"/{id}/delete", accountErrors(domain(h.remove)))
}

func newSafeView(f safes.Safe, index []byte) safeView {
	return safeView{f.ID, f.Header, f.Revision, index}
}

// hold reserves memory for an index of n bytes and allows as much time as a slow connection needs for it.
func (h safeHandlers) hold(ctx context.Context, w http.ResponseWriter, userID string, n int64) (release func(), err error) {
	if n <= smallMemory {
		return func() {}, nil
	}
	if n <= DefaultBodyLimit {
		return h.small.Wait(ctx, userID)
	}
	leave, ok := h.slots.Try(userID)
	if !ok {
		return nil, RateLimited(time.Second)
	}
	if !h.memory.reserve(n*safeCopies, safeMemory) {
		leave()
		return nil, RateLimited(5 * time.Second)
	}
	limit := safeIndexTime + time.Duration(n/safeMinSpeed)*time.Second
	setDeadlines(w, limit, 2*limit)
	return func() { h.memory.give(n * safeCopies); leave() }, nil
}

func (h safeHandlers) list(w http.ResponseWriter, r *http.Request) error {
	list, err := h.safes.List(r.Context(), caller(r).UserID)
	if err != nil {
		return err
	}
	settings, err := h.settings.Get(r.Context())
	if err != nil {
		return err
	}
	// Only the browser knows how large a file in a safe is, so it has to apply the limit.
	out := struct {
		Safes        []safeView `json:"safes"`
		MaxFileBytes int64      `json:"max_file_bytes"`
	}{make([]safeView, len(list)), settings.MaxFileBytes}
	for i, f := range list {
		out.Safes[i] = newSafeView(f, nil)
	}
	return WriteJSON(w, http.StatusOK, out)
}

func (h safeHandlers) get(w http.ResponseWriter, r *http.Request) error {
	userID, id := caller(r).UserID, r.PathValue("id")
	size, err := h.safes.IndexSize(r.Context(), userID, id)
	if err != nil {
		return err
	}
	release, err := h.hold(r.Context(), w, userID, size)
	if err != nil {
		return err
	}
	defer release()
	f, index, err := h.safes.Get(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newSafeView(f, index))
}

func (h safeHandlers) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ID           string `json:"id"`
		VaultVersion int64  `json:"vault_version"`
		Header       Bytes  `json:"header"`
		Index        Bytes  `json:"index_envelope"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkID("id", in.ID),
		checkEnvelope("header", encryption.ValidSafeHeader(in.Header)),
		checkEnvelope("index_envelope", encryption.ValidSafeIndex(in.Index)),
	); err != nil {
		return err
	}
	f, err := h.safes.Create(r.Context(), actor(r), safes.New{ID: in.ID, VaultVersion: in.VaultVersion, Header: in.Header, Index: in.Index})
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newSafeView(f, nil))
}

func (h safeHandlers) replaceHeader(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Previous Bytes `json:"previous"`
		Header   Bytes `json:"header"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := checkEnvelope("header", encryption.ValidSafeHeader(in.Header)); err != nil {
		return err
	}
	return noContent(w, h.safes.ReplaceHeader(r.Context(), caller(r), r.PathValue("id"), in.Previous, in.Header))
}

func checkBlockIDs(field string, ids []string) error {
	for _, id := range ids {
		if err := checkID(field, id); err != nil {
			return err
		}
	}
	return nil
}

func (h safeHandlers) saveIndex(w http.ResponseWriter, r *http.Request) error {
	limit := int64(safeBodyLimit)
	if r.ContentLength < 0 {
		limit = DefaultBodyLimit
	} else if r.ContentLength > limit {
		return TooLarge("the index is too large")
	}
	release, err := h.hold(r.Context(), w, caller(r).UserID, r.ContentLength)
	if err != nil {
		return err
	}
	defer release()
	if r.ContentLength > DefaultBodyLimit {
		// A sender that stalls would otherwise keep the reserved memory from everyone else.
		r.Body = struct {
			io.Reader
			io.Closer
		}{newPacedReader(w, r.Body, limit+1), r.Body}
	}
	var in struct {
		Revision int64    `json:"revision"`
		Index    Bytes    `json:"index_envelope"`
		Add      []string `json:"add"`
		Remove   []string `json:"remove"`
	}
	if err := DecodeJSON(w, r, &in, limit); err != nil {
		return err
	}
	if err := firstError(
		checkEnvelope("index_envelope", encryption.ValidSafeIndex(in.Index)),
		checkBlockIDs("add", in.Add),
		checkBlockIDs("remove", in.Remove),
	); err != nil {
		return err
	}
	// Only the deletion of removed blocks can take long.
	setDeadlines(w, safeIndexTime, diskWorkLimit)
	revision, err := h.safes.SaveIndex(r.Context(), caller(r), r.PathValue("id"),
		safes.IndexChange{Revision: in.Revision, Index: in.Index, Add: in.Add, Remove: in.Remove})
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Revision int64 `json:"revision"`
	}{revision})
}

func (h safeHandlers) discard(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Blocks []string `json:"blocks"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := checkBlockIDs("blocks", in.Blocks); err != nil {
		return err
	}
	return noContent(w, h.safes.Discard(r.Context(), caller(r), r.PathValue("id"), in.Blocks))
}

// remove asks for the account password, because nothing brings a safe back.
func (h safeHandlers) remove(w http.ResponseWriter, r *http.Request) error {
	authKey, err := readAuthKey(w, r)
	if err != nil {
		return err
	}
	if _, err := h.auth.ProvePassword(r.Context(), caller(r), authKey, ClientIP(r)); err != nil {
		return err
	}
	return noContent(w, h.safes.Delete(r.Context(), actor(r), r.PathValue("id")))
}

func readChecksum(r *http.Request) (sum [sha256.Size]byte, err error) {
	header := r.Header.Get("X-Chunk-SHA256")
	if len(header) == hex.EncodedLen(len(sum)) {
		if _, err := hex.Decode(sum[:], []byte(header)); err == nil {
			return sum, nil
		}
	}
	return sum, BadRequest("X-Chunk-SHA256 must be 64 hexadecimal characters")
}

func (h safeHandlers) putBlock(w http.ResponseWriter, r *http.Request) error {
	sum, err := readChecksum(r)
	if err != nil {
		return err
	}
	block := r.PathValue("block")
	if err := checkID("block", block); err != nil {
		return err
	}
	return noContent(w, h.safes.PutBlock(r.Context(), caller(r), r.PathValue("id"), block, r.Body, r.ContentLength, sum))
}

func (h safeHandlers) block(w http.ResponseWriter, r *http.Request) error {
	f, size, err := h.safes.OpenBlock(r.Context(), caller(r).UserID, r.PathValue("id"), r.PathValue("block"))
	return writeChunk(w, f, size, err)
}
