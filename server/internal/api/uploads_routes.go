package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"

	"pavilion/server/internal/encryption"
	"pavilion/server/internal/files"
	"pavilion/server/internal/uploads"
)

type uploadJSON struct {
	ContentID     string  `json:"content_id"`
	NodeID        string  `json:"node_id"`
	ParentID      *string `json:"parent_id"`
	ChunkSize     int64   `json:"chunk_size"`
	ChunkCount    int64   `json:"chunk_count"`
	EncryptedSize int64   `json:"encrypted_size"`
	Received      []int64 `json:"received"`
	ExpiresAt     int64   `json:"expires_at"`
}

func newUploadJSON(u uploads.Upload) uploadJSON {
	return uploadJSON{u.ContentID, u.NodeID, u.ParentID, u.ChunkSize, u.ChunkCount, u.EncryptedSize, u.Received, u.ExpiresAt}
}

type uploadHandlers struct {
	uploads *uploads.Service
}

func (h uploadHandlers) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ContentID     string  `json:"content_id"`
		NodeID        string  `json:"node_id"`
		ParentID      *string `json:"parent_id"`
		ChunkSize     int64   `json:"chunk_size"`
		ChunkCount    int64   `json:"chunk_count"`
		EncryptedSize int64   `json:"encrypted_size"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := firstError(
		checkID("content_id", in.ContentID),
		checkID("node_id", in.NodeID),
		checkOptionalID("parent_id", in.ParentID),
	); err != nil {
		return err
	}
	u, err := h.uploads.Create(r.Context(), caller(r), uploads.New{
		ContentID: in.ContentID, NodeID: in.NodeID, ParentID: in.ParentID,
		Layout: files.Layout{EncryptedSize: in.EncryptedSize, ChunkSize: in.ChunkSize, ChunkCount: in.ChunkCount},
	})
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newUploadJSON(u))
}

func (h uploadHandlers) list(w http.ResponseWriter, r *http.Request) error {
	list, err := h.uploads.List(r.Context(), caller(r).UserID)
	if err != nil {
		return err
	}
	out := struct {
		Uploads []uploadJSON `json:"uploads"`
	}{make([]uploadJSON, len(list))}
	for i, u := range list {
		out.Uploads[i] = newUploadJSON(u)
	}
	return WriteJSON(w, http.StatusOK, out)
}

func (h uploadHandlers) get(w http.ResponseWriter, r *http.Request) error {
	u, err := h.uploads.Get(r.Context(), caller(r).UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newUploadJSON(u))
}

func (h uploadHandlers) putChunk(w http.ResponseWriter, r *http.Request) error {
	index, ok := parseIndex(r)
	if !ok {
		return BadRequest("chunk index is not valid")
	}
	var sum [sha256.Size]byte
	header := r.Header.Get("X-Chunk-SHA256")
	if len(header) != hex.EncodedLen(len(sum)) {
		return BadRequest("X-Chunk-SHA256 must be 64 hexadecimal characters")
	}
	if _, err := hex.Decode(sum[:], []byte(header)); err != nil {
		return BadRequest("X-Chunk-SHA256 must be 64 hexadecimal characters")
	}
	return noContent(w, h.uploads.PutChunk(r.Context(), caller(r), r.PathValue("id"), index, r.Body, r.ContentLength, sum))
}

func (h uploadHandlers) commit(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		RecordsRoot        Bytes  `json:"records_root"`
		KeyEnvelope        Bytes  `json:"key_envelope"`
		VaultVersion       *int64 `json:"vault_version"`
		MetaEnvelope       Bytes  `json:"meta_envelope"`
		ContentKeyEnvelope Bytes  `json:"content_key_envelope"`
		ManifestEnvelope   Bytes  `json:"manifest_envelope"`
		Revision           *int64 `json:"revision"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if len(in.RecordsRoot) != sha256.Size {
		return BadRequest("records_root must be 32 bytes")
	}
	if err := firstError(
		checkEnvelope("meta_envelope", encryption.ValidMetadata(in.MetaEnvelope)),
		checkEnvelope("content_key_envelope", encryption.ValidSymmetric(in.ContentKeyEnvelope, encryption.KeyLen)),
		checkEnvelope("manifest_envelope", encryption.ValidSymmetric(in.ManifestEnvelope, manifestLen)),
	); err != nil {
		return err
	}
	c := uploads.Commit{
		RecordsRoot: [sha256.Size]byte(in.RecordsRoot), Revision: in.Revision,
		MetaEnvelope: in.MetaEnvelope, ContentKeyEnvelope: in.ContentKeyEnvelope, ManifestEnvelope: in.ManifestEnvelope,
	}
	if in.Revision == nil {
		if in.VaultVersion == nil {
			return BadRequest("send key_envelope and vault_version for a new file, or revision for an existing one")
		}
		if err := checkEnvelope("key_envelope", encryption.ValidSymmetric(in.KeyEnvelope, encryption.KeyLen)); err != nil {
			return err
		}
		c.KeyEnvelope, c.VaultVersion = in.KeyEnvelope, *in.VaultVersion
	} else if in.KeyEnvelope != nil || in.VaultVersion != nil {
		return BadRequest("send key_envelope and vault_version for a new file, or revision for an existing one")
	}
	n, err := h.uploads.Commit(r.Context(), caller(r), r.PathValue("id"), c)
	return writeNode(w, n, err)
}

func (h uploadHandlers) abort(w http.ResponseWriter, r *http.Request) error {
	return noContent(w, h.uploads.Abort(r.Context(), caller(r), r.PathValue("id")))
}
