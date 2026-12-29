package api

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/encryption"
	"pavilion/server/internal/sharing"
)

type recipientJSON struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type shareJSON struct {
	ID        string         `json:"id"`
	NodeIDs   []string       `json:"node_ids"`
	ItemCount int64          `json:"item_count"`
	Type      string         `json:"type"`
	Recipient *recipientJSON `json:"recipient"`
	CreatedAt int64          `json:"created_at"`
	ExpiresAt *int64         `json:"expires_at"`
}

func newShareJSON(s sharing.Share) shareJSON {
	out := shareJSON{ID: s.ID, NodeIDs: s.Roots, ItemCount: s.ItemCount, Type: s.Type, CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt}
	if s.RecipientID != nil && s.RecipientName != nil {
		out.Recipient = &recipientJSON{*s.RecipientID, *s.RecipientName}
	}
	return out
}

type shareUserJSON struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	PublicKey Bytes  `json:"public_key"`
}

type sharedItemJSON struct {
	NodeID       string       `json:"node_id"`
	ParentID     *string      `json:"parent_id"`
	Kind         string       `json:"kind"`
	KeyEnvelope  Bytes        `json:"key_envelope"`
	MetaEnvelope Bytes        `json:"meta_envelope"`
	Content      *contentJSON `json:"content"`
}

func newSharedItemJSON(item sharing.ReceivedItem) sharedItemJSON {
	out := sharedItemJSON{item.NodeID, item.ParentID, item.Kind, item.KeyEnvelope, item.MetaEnvelope, nil}
	if item.Content != nil {
		content := newContentJSON(*item.Content)
		out.Content = &content
	}
	return out
}

// sharedWriter encodes shares one item at a time, separated by commas.
type sharedWriter struct {
	out io.Writer
	// public leaves out what visitors of a link do not need to know.
	public bool
	share  sharing.Received
	shares int
	items  int
}

func (w *sharedWriter) write(before string, v any, after string) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w.out, before+string(body)+after)
	return err
}

func (w *sharedWriter) Begin(r sharing.Received) error {
	before := ""
	if w.shares > 0 {
		before = ","
	}
	w.share, w.items = r, 0
	w.shares++
	if err := w.write(before+`{"id":`, r.ID, `,"envelope":`); err != nil {
		return err
	}
	if err := w.write("", Bytes(r.Envelope), ""); err != nil {
		return err
	}
	if !w.public {
		if err := w.write(`,"owner":`, shareUserJSON{r.Owner.ID, r.Owner.Username, r.Owner.PublicKey}, ""); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w.out, `,"items":[`)
	return err
}

func (w *sharedWriter) Item(item sharing.ReceivedItem) error {
	before := ""
	if w.items > 0 {
		before = ","
	}
	w.items++
	return w.write(before, newSharedItemJSON(item), "")
}

func (w *sharedWriter) End(fileCount int64) error {
	if err := w.write(`],"expires_at":`, w.share.ExpiresAt, ""); err != nil {
		return err
	}
	if !w.public {
		if err := w.write(`,"file_count":`, fileCount, ""); err != nil {
			return err
		}
		if err := w.write(`,"created_at":`, w.share.CreatedAt, ""); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w.out, "}")
	return err
}

type shareHandlers struct {
	sharing  *sharing.Service
	settings *admin.SettingsStore
	deps     *Deps
}

func (h shareHandlers) lookup(w http.ResponseWriter, r *http.Request) error {
	u, err := h.sharing.Lookup(r.Context(), r.URL.Query().Get("username"))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, shareUserJSON{u.ID, u.Username, u.PublicKey})
}

func (h shareHandlers) list(w http.ResponseWriter, r *http.Request) error {
	list, err := h.sharing.List(r.Context(), caller(r).UserID)
	if err != nil {
		return err
	}
	settings, err := h.settings.Get(r.Context())
	if err != nil {
		return err
	}
	type linkPolicy struct {
		Enabled    bool  `json:"enabled"`
		MaxTTLDays int64 `json:"max_ttl_days"`
	}
	out := struct {
		Shares     []shareJSON `json:"shares"`
		LinkPolicy linkPolicy  `json:"link_policy"`
	}{make([]shareJSON, len(list)), linkPolicy{settings.PublicLinksEnabled, settings.MaxLinkTTLDays}}
	for i, s := range list {
		out.Shares[i] = newShareJSON(s)
	}
	return WriteJSON(w, http.StatusOK, out)
}

func (h shareHandlers) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ID          string  `json:"id"`
		Type        string  `json:"type"`
		RecipientID *string `json:"recipient_id"`
		Envelope    Bytes   `json:"envelope"`
		ExpiresAt   *int64  `json:"expires_at"`
		Items       []struct {
			NodeID      string `json:"node_id"`
			KeyEnvelope Bytes  `json:"key_envelope"`
		} `json:"items"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	if err := firstError(checkID("id", in.ID), checkOptionalID("recipient_id", in.RecipientID)); err != nil {
		return err
	}
	var envelopeErr error
	switch in.Type {
	case sharing.TypeUser:
		if in.RecipientID == nil {
			return BadRequest("recipient_id is required")
		}
		envelopeErr = encryption.ValidHPKE(in.Envelope)
	case sharing.TypeLink:
		if in.RecipientID != nil {
			return BadRequest("a link has no recipient")
		}
		envelopeErr = encryption.ValidSymmetric(in.Envelope, encryption.KeyLen)
	default:
		return BadRequest("type must be user or link")
	}
	if err := checkEnvelope("envelope", envelopeErr); err != nil {
		return err
	}
	if len(in.Items) == 0 || len(in.Items) > sharing.MaxItems {
		return BadRequest(fmt.Sprintf("items must hold 1 to %d files and folders", sharing.MaxItems))
	}
	items := make([]sharing.Item, len(in.Items))
	seen := make(map[string]bool, len(in.Items))
	for i, item := range in.Items {
		if err := firstError(
			checkID("node_id", item.NodeID),
			checkEnvelope("key_envelope", encryption.ValidSymmetric(item.KeyEnvelope, encryption.KeyLen)),
		); err != nil {
			return err
		}
		if seen[item.NodeID] {
			return BadRequest("items must not repeat a node_id")
		}
		seen[item.NodeID] = true
		items[i] = sharing.Item{NodeID: item.NodeID, KeyEnvelope: item.KeyEnvelope}
	}
	s, err := h.sharing.Create(r.Context(), actor(r), sharing.New{
		ID: in.ID, Type: in.Type, RecipientID: in.RecipientID, Envelope: in.Envelope, ExpiresAt: in.ExpiresAt, Items: items,
	})
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newShareJSON(s))
}

func (h shareHandlers) remove(w http.ResponseWriter, r *http.Request) error {
	return noContent(w, h.sharing.Delete(r.Context(), actor(r), r.PathValue("id")))
}

func (h shareHandlers) incoming(w http.ResponseWriter, r *http.Request) error {
	return h.deps.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		if _, err := io.WriteString(out, `{"shares":[`); err != nil {
			return err
		}
		if err := h.sharing.Incoming(ctx, caller(r).UserID, &sharedWriter{out: out}); err != nil {
			return err
		}
		_, err := io.WriteString(out, "]}")
		return err
	})
}

func (h shareHandlers) items(w http.ResponseWriter, r *http.Request) error {
	return h.deps.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		return h.sharing.Items(ctx, caller(r).UserID, r.PathValue("id"), &sharedWriter{out: out})
	})
}

func sharedChunk(r *http.Request) (sharing.Chunk, bool) {
	index, ok := parseIndex(r)
	return sharing.Chunk{ShareID: r.PathValue("id"), NodeID: r.PathValue("nodeId"), ContentID: r.URL.Query().Get("content"), Index: index}, ok
}

func (h shareHandlers) chunk(w http.ResponseWriter, r *http.Request) error {
	c, ok := sharedChunk(r)
	if !ok {
		return NotFound("chunk not found")
	}
	f, size, err := h.sharing.OpenChunk(r.Context(), caller(r).UserID, c)
	return writeChunk(w, f, size, err)
}

func (h shareHandlers) public(w http.ResponseWriter, r *http.Request) error {
	return h.deps.sendPublic(w, r, func(ctx context.Context, out io.Writer) error {
		return h.sharing.Public(ctx, r.PathValue("id"), &sharedWriter{out: out, public: true})
	})
}

func (h shareHandlers) publicChunk(w http.ResponseWriter, r *http.Request) error {
	c, ok := sharedChunk(r)
	if !ok {
		return NotFound("chunk not found")
	}
	f, size, err := h.sharing.OpenPublicChunk(r.Context(), c)
	return writeChunk(w, f, size, err)
}
