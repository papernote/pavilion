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

// listQuery reads which nodes to list; without a view, a nil parent is the root.
func listQuery(r *http.Request) (parent *string, view string, err error) {
	q := r.URL.Query()
	id, view := q.Get("parent"), q.Get("view")
	if (id == "") == (view == "") {
		return nil, "", BadRequest("use either parent or view")
	}
	if view != "" || id == "root" {
		return nil, view, nil
	}
	return &id, "", nil
}

func (h nodeHandlers) list(w http.ResponseWriter, r *http.Request) error {
	parent, view, err := listQuery(r)
	if err != nil {
		return err
	}
	return h.deps.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		list := jsonList{out: out, name: "nodes"}
		add := func(n files.Node) error { return list.add(newNodeJSON(n)) }
		var err error
		if view != "" {
			err = h.files.View(ctx, caller(r).UserID, view, add)
		} else {
			err = h.files.Children(ctx, caller(r).UserID, parent, add)
		}
		if err != nil {
			return err
		}
		return list.end()
	})
}

// jsonList encodes one item at a time, so that memory does not depend on their number.
type jsonList struct {
	out  io.Writer
	name string
	any  bool
}

func (l *jsonList) add(v any) error {
	item, err := json.Marshal(v)
	if err != nil {
		return err
	}
	before := ","
	if !l.any {
		before, l.any = `{"`+l.name+`":[`, true
	}
	if _, err := io.WriteString(l.out, before); err != nil {
		return err
	}
	_, err = l.out.Write(item)
	return err
}

func (l *jsonList) end() error { return l.endWith("") }

// endWith adds more encoded members after the list.
func (l *jsonList) endWith(members string) error {
	after := "]" + members + "}"
	if !l.any {
		after = `{"` + l.name + `":[` + after
	}
	_, err := io.WriteString(l.out, after)
	return err
}

func (h nodeHandlers) get(w http.ResponseWriter, r *http.Request) error {
	n, err := h.files.Get(r.Context(), caller(r).UserID, r.PathValue("id"))
	return writeNode(w, n, err)
}

type folderSizeJSON struct {
	ID   string `json:"id"`
	Size int64  `json:"size"`
}

func (h nodeHandlers) sizes(w http.ResponseWriter, r *http.Request) error {
	parent, view, err := listQuery(r)
	if err != nil {
		return err
	}
	return h.deps.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		list := jsonList{out: out, name: "sizes"}
		add := func(f files.FolderSize) error { return list.add(folderSizeJSON(f)) }
		var err error
		if view != "" {
			err = h.files.ViewSizes(ctx, caller(r).UserID, view, add)
		} else {
			err = h.files.ChildSizes(ctx, caller(r).UserID, parent, add)
		}
		if err != nil {
			return err
		}
		return list.end()
	})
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

const maxExactNodes = 1000

func (h nodeHandlers) removeExact(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Nodes []struct {
			ID       string `json:"id"`
			Revision int64  `json:"revision"`
		} `json:"nodes"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if len(in.Nodes) > maxExactNodes {
		return BadRequest("nodes can hold at most 1000 entries")
	}
	nodes := make([]folders.Version, len(in.Nodes))
	for i, n := range in.Nodes {
		nodes[i] = folders.Version(n)
	}
	deleted, err := h.folders.DeleteExact(r.Context(), actor(r), nodes)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Deleted []string `json:"deleted"`
	}{deleted})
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

func (h nodeHandlers) countExpired(w http.ResponseWriter, r *http.Request) error {
	days, err := strconv.ParseInt(r.URL.Query().Get("days"), 10, 64)
	if err != nil {
		return BadRequest("days must be a number")
	}
	items, err := h.folders.CountExpired(r.Context(), caller(r).UserID, days)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, map[string]int64{"items": items})
}

func (h nodeHandlers) setTrashDays(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Days int64 `json:"days"`
		// Items is how many deletions the user has agreed to.
		Items int64 `json:"items"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	return noContent(w, h.folders.SetTrashDays(r.Context(), actor(r), in.Days, in.Items))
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
