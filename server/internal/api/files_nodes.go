package api

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"os"
	"strconv"

	"pavilion/server/internal/encryption"
	"pavilion/server/internal/files"
	"pavilion/server/internal/folders"
	"pavilion/server/internal/identity"
)

const manifestLen = 56

type contentJSON struct {
	ID               string `json:"id"`
	EncryptedSize    int64  `json:"encrypted_size"`
	ChunkSize        int64  `json:"chunk_size"`
	ChunkCount       int64  `json:"chunk_count"`
	KeyEnvelope      Bytes  `json:"key_envelope"`
	ManifestEnvelope Bytes  `json:"manifest_envelope"`
}

func newContentJSON(c files.Content) contentJSON {
	return contentJSON{c.ID, c.EncryptedSize, c.ChunkSize, c.ChunkCount, c.KeyEnvelope, c.ManifestEnvelope}
}

type nodeJSON struct {
	ID           string       `json:"id"`
	ParentID     *string      `json:"parent_id"`
	Kind         string       `json:"kind"`
	KeyEnvelope  Bytes        `json:"key_envelope"`
	MetaEnvelope Bytes        `json:"meta_envelope"`
	Content      *contentJSON `json:"content"`
	Starred      bool         `json:"starred"`
	Revision     int64        `json:"revision"`
	CreatedAt    int64        `json:"created_at"`
	UpdatedAt    int64        `json:"updated_at"`
	TrashedAt    *int64       `json:"trashed_at"`
}

func newNodeJSON(n files.Node) nodeJSON {
	out := nodeJSON{n.ID, n.ParentID, n.Kind, n.KeyEnvelope, n.MetaEnvelope, nil, n.Starred, n.Revision, n.CreatedAt, n.UpdatedAt, n.TrashedAt}
	if n.Content != nil {
		c := newContentJSON(*n.Content)
		out.Content = &c
	}
	return out
}

func writeNode(w http.ResponseWriter, n files.Node, err error) error {
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newNodeJSON(n))
}

func noContent(w http.ResponseWriter, err error) error {
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type nodeHandlers struct {
	files   *files.Service
	folders *folders.Service
	deps    *Deps
}

func (h nodeHandlers) list(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	parent, view := q.Get("parent"), q.Get("view")
	if (parent == "") == (view == "") {
		return BadRequest("use either parent or view")
	}
	return h.deps.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		list := nodeList{out: out}
		var err error
		switch {
		case view != "":
			err = h.files.View(ctx, caller(r).UserID, view, list.add)
		case parent == "root":
			err = h.files.Children(ctx, caller(r).UserID, nil, list.add)
		default:
			err = h.files.Children(ctx, caller(r).UserID, &parent, list.add)
		}
		if err != nil {
			return err
		}
		return list.end()
	})
}

// nodeList encodes one node at a time, so that memory does not depend on their number.
type nodeList struct {
	out io.Writer
	any bool
}

func (l *nodeList) add(n files.Node) error {
	item, err := json.Marshal(newNodeJSON(n))
	if err != nil {
		return err
	}
	before := ","
	if !l.any {
		before, l.any = `{"nodes":[`, true
	}
	if _, err := io.WriteString(l.out, before); err != nil {
		return err
	}
	_, err = l.out.Write(item)
	return err
}

func (l *nodeList) end() error {
	after := "]}"
	if !l.any {
		after = `{"nodes":[]}`
	}
	_, err := io.WriteString(l.out, after)
	return err
}

func (h nodeHandlers) get(w http.ResponseWriter, r *http.Request) error {
	n, err := h.files.Get(r.Context(), caller(r).UserID, r.PathValue("id"))
	return writeNode(w, n, err)
}

func (h nodeHandlers) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ID           string  `json:"id"`
		ParentID     *string `json:"parent_id"`
		VaultVersion int64   `json:"vault_version"`
		KeyEnvelope  Bytes   `json:"key_envelope"`
		MetaEnvelope Bytes   `json:"meta_envelope"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkID("id", in.ID),
		checkOptionalID("parent_id", in.ParentID),
		checkEnvelope("key_envelope", encryption.ValidSymmetric(in.KeyEnvelope, encryption.KeyLen)),
		checkEnvelope("meta_envelope", encryption.ValidMetadata(in.MetaEnvelope)),
	); err != nil {
		return err
	}
	n, err := h.folders.Create(r.Context(), caller(r), folders.NewFolder{
		ID: in.ID, ParentID: in.ParentID, VaultVersion: in.VaultVersion, KeyEnvelope: in.KeyEnvelope, MetaEnvelope: in.MetaEnvelope,
	})
	return writeNode(w, n, err)
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// checkWrite requires the scope that matches the kind of the addressed node.
func (h nodeHandlers) checkWrite(r *http.Request) error {
	n, err := h.files.Get(r.Context(), caller(r).UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if n.Kind == files.KindFolder {
		return CheckScope(caller(r), identity.FoldersWrite)
	}
	return CheckScope(caller(r), identity.FilesWrite)
}

func (h nodeHandlers) update(w http.ResponseWriter, r *http.Request) error {
	if err := h.checkWrite(r); err != nil {
		return err
	}
	var in struct {
		Revision     int64      `json:"revision"`
		MetaEnvelope Bytes      `json:"meta_envelope"`
		ParentID     optionalID `json:"parent_id"`
		Starred      *bool      `json:"starred"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if in.MetaEnvelope == nil && !in.ParentID.set && in.Starred == nil {
		return BadRequest("nothing to change")
	}
	if in.MetaEnvelope != nil {
		if err := checkEnvelope("meta_envelope", encryption.ValidMetadata(in.MetaEnvelope)); err != nil {
			return err
		}
	}
	if err := checkOptionalID("parent_id", in.ParentID.id); err != nil {
		return err
	}
	n, err := h.folders.Update(r.Context(), caller(r), r.PathValue("id"), folders.Change{
		Revision: in.Revision, MetaEnvelope: in.MetaEnvelope, Move: in.ParentID.set, ParentID: in.ParentID.id, Starred: in.Starred,
	})
	return writeNode(w, n, err)
}

func (h nodeHandlers) copy(w http.ResponseWriter, r *http.Request) error {
	if err := h.checkWrite(r); err != nil {
		return err
	}
	var in struct {
		ID                 string  `json:"id"`
		ParentID           *string `json:"parent_id"`
		ContentID          string  `json:"content_id"`
		VaultVersion       int64   `json:"vault_version"`
		KeyEnvelope        Bytes   `json:"key_envelope"`
		MetaEnvelope       Bytes   `json:"meta_envelope"`
		ContentKeyEnvelope Bytes   `json:"content_key_envelope"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkID("id", in.ID),
		checkOptionalID("parent_id", in.ParentID),
		checkID("content_id", in.ContentID),
		checkEnvelope("key_envelope", encryption.ValidSymmetric(in.KeyEnvelope, encryption.KeyLen)),
		checkEnvelope("meta_envelope", encryption.ValidMetadata(in.MetaEnvelope)),
		checkEnvelope("content_key_envelope", encryption.ValidSymmetric(in.ContentKeyEnvelope, encryption.KeyLen)),
	); err != nil {
		return err
	}
	n, err := h.files.Copy(r.Context(), caller(r), r.PathValue("id"), files.Copy{
		ID: in.ID, ParentID: in.ParentID, ContentID: in.ContentID, VaultVersion: in.VaultVersion,
		KeyEnvelope: in.KeyEnvelope, MetaEnvelope: in.MetaEnvelope, ContentKeyEnvelope: in.ContentKeyEnvelope,
	})
	return writeNode(w, n, err)
}

func (h nodeHandlers) trash(w http.ResponseWriter, r *http.Request) error {
	n, err := h.folders.Trash(r.Context(), caller(r), r.PathValue("id"))
	return writeNode(w, n, err)
}

func (h nodeHandlers) restore(w http.ResponseWriter, r *http.Request) error {
	n, err := h.folders.Restore(r.Context(), caller(r), r.PathValue("id"))
	return writeNode(w, n, err)
}

func (h nodeHandlers) remove(w http.ResponseWriter, r *http.Request) error {
	return noContent(w, h.folders.Delete(r.Context(), actor(r), r.PathValue("id")))
}

func (h nodeHandlers) emptyTrash(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Before *int64 `json:"before"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if in.Before == nil {
		return BadRequest("before is required")
	}
	return noContent(w, h.folders.EmptyTrash(r.Context(), actor(r), *in.Before))
}

func (h nodeHandlers) chunk(w http.ResponseWriter, r *http.Request) error {
	index, ok := parseIndex(r)
	if !ok {
		return NotFound("chunk not found")
	}
	f, size, err := h.files.OpenChunk(r.Context(), caller(r).UserID, r.PathValue("id"), r.PathValue("contentId"), index)
	return writeChunk(w, f, size, err)
}

func writeChunk(w http.ResponseWriter, f *os.File, size int64, err error) error {
	if err != nil {
		return err
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	// A short body makes net/http cut the connection, so the client sees the failure.
	io.CopyN(w, f, size)
	return nil
}
