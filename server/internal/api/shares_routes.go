package api

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"

	"pavilion/server/internal/admin"
	"pavilion/server/internal/auth"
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
	Password  bool           `json:"has_password,omitzero"`
	Updates   bool           `json:"updates,omitzero"`
}

func newShareJSON(s sharing.Share) shareJSON {
	return shareJSON{ID: s.ID, NodeIDs: s.Roots, ItemCount: s.ItemCount, Type: s.Type, CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt,
		Recipient: newRecipientJSON(s), Password: s.HasPassword(), Updates: s.Updates}
}

func newRecipientJSON(s sharing.Share) *recipientJSON {
	if s.RecipientID == nil || s.RecipientName == nil {
		return nil
	}
	return &recipientJSON{*s.RecipientID, *s.RecipientName}
}

type shareKeyJSON struct {
	NodeID      string `json:"node_id"`
	KeyEnvelope Bytes  `json:"key_envelope"`
}

func readShareItems(in []shareKeyJSON) ([]sharing.Item, error) {
	if len(in) == 0 || len(in) > sharing.MaxItems {
		return nil, BadRequest(fmt.Sprintf("items must hold 1 to %d files and folders", sharing.MaxItems))
	}
	items := make([]sharing.Item, len(in))
	seen := make(map[string]bool, len(in))
	for i, item := range in {
		if err := firstError(
			checkID("node_id", item.NodeID),
			checkEnvelope("key_envelope", encryption.ValidSymmetric(item.KeyEnvelope, encryption.KeyLen)),
		); err != nil {
			return nil, err
		}
		if seen[item.NodeID] {
			return nil, BadRequest("items must not repeat a node_id")
		}
		seen[item.NodeID] = true
		items[i] = sharing.Item{NodeID: item.NodeID, KeyEnvelope: item.KeyEnvelope}
	}
	return items, nil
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
	guesses  *auth.Limiter
}

func (h shareHandlers) lookup(w http.ResponseWriter, r *http.Request) error {
	u, err := h.sharing.Lookup(r.Context(), r.URL.Query().Get("username"))
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, shareUserJSON{u.ID, u.Username, u.PublicKey})
}

func (h shareHandlers) list(w http.ResponseWriter, r *http.Request) error {
	settings, err := h.settings.Get(r.Context())
	if err != nil {
		return err
	}
	policy, err := json.Marshal(struct {
		Enabled    bool  `json:"enabled"`
		MaxTTLDays int64 `json:"max_ttl_days"`
	}{settings.PublicLinksEnabled, settings.MaxLinkTTLDays})
	if err != nil {
		return err
	}
	return h.deps.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		list := jsonList{out: out, name: "shares"}
		if err := h.sharing.List(ctx, caller(r).UserID, func(s sharing.Share) error { return list.add(newShareJSON(s)) }); err != nil {
			return err
		}
		return list.endWith(`,"link_policy":` + string(policy))
	})
}

func (h shareHandlers) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		ID            string         `json:"id"`
		Type          string         `json:"type"`
		RecipientID   *string        `json:"recipient_id"`
		Envelope      Bytes          `json:"envelope"`
		ExpiresAt     *int64         `json:"expires_at"`
		Items         []shareKeyJSON `json:"items"`
		OwnerEnvelope Bytes          `json:"owner_envelope"`
		VaultVersion  int64          `json:"vault_version"`
		Password      *struct {
			KDF   kdfView `json:"kdf"`
			Proof Bytes   `json:"proof"`
		} `json:"password"`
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
		if in.Password != nil {
			return BadRequest("only a link can have a password")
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
	var password *sharing.Password
	if in.Password != nil {
		password = &sharing.Password{KDF: in.Password.KDF.kdf(), Proof: in.Password.Proof}
		if err := firstError(checkEnvelope("password/kdf", password.KDF.Validate()), checkKey("password/proof", password.Proof)); err != nil {
			return err
		}
	}
	if in.OwnerEnvelope != nil {
		if err := checkSealedKey("owner_envelope", in.OwnerEnvelope); err != nil {
			return err
		}
	}
	items, err := readShareItems(in.Items)
	if err != nil {
		return err
	}
	s, err := h.sharing.Create(r.Context(), actor(r), sharing.New{
		ID: in.ID, Type: in.Type, RecipientID: in.RecipientID, Envelope: in.Envelope, ExpiresAt: in.ExpiresAt, Items: items, Password: password,
		OwnerEnvelope: in.OwnerEnvelope, VaultVersion: in.VaultVersion,
	})
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, newShareJSON(s))
}

type incompleteShareJSON struct {
	ID            string         `json:"id"`
	Type          string         `json:"type"`
	Recipient     *recipientJSON `json:"recipient"`
	OwnerEnvelope Bytes          `json:"owner_envelope"`
	Missing       int64          `json:"missing"`
	// Items are sealed under the vault key, unlike in other answers about shares.
	Items []shareKeyJSON `json:"items"`
}

// incomplete lists the shares that take new items, with those that the owner still has to add.
func (h shareHandlers) incomplete(w http.ResponseWriter, r *http.Request) error {
	return h.deps.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		list := jsonList{out: out, name: "shares"}
		if err := h.sharing.Incomplete(ctx, caller(r).UserID, func(u sharing.Updating) error {
			items := make([]shareKeyJSON, len(u.Items))
			for i, item := range u.Items {
				items[i] = shareKeyJSON{item.NodeID, item.KeyEnvelope}
			}
			return list.add(incompleteShareJSON{u.ID, u.Type, newRecipientJSON(u.Share), u.OwnerEnvelope, u.Missing, items})
		}); err != nil {
			return err
		}
		return list.end()
	})
}

func (h shareHandlers) addItems(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Items []shareKeyJSON `json:"items"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	items, err := readShareItems(in.Items)
	if err != nil {
		return err
	}
	added, err := h.sharing.Add(r.Context(), actor(r), r.PathValue("id"), items)
	if err != nil {
		return err
	}
	return WriteJSON(w, http.StatusOK, struct {
		Added int `json:"added"`
	}{added})
}

func (h shareHandlers) stopUpdates(w http.ResponseWriter, r *http.Request) error {
	return noContent(w, h.sharing.StopUpdates(r.Context(), actor(r), r.PathValue("id")))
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

const linkAccessHeader = "X-Link-Access"

// linkAccess ignores a malformed token, because the visitor then gets the password form.
func linkAccess(r *http.Request) []byte {
	token, _ := base64.RawURLEncoding.DecodeString(r.Header.Get(linkAccessHeader))
	return token
}

func (h shareHandlers) public(w http.ResponseWriter, r *http.Request) error {
	return h.deps.sendPublic(w, r, func(ctx context.Context, out io.Writer) error {
		id := r.PathValue("id")
		err := h.sharing.Public(ctx, id, linkAccess(r), &sharedWriter{out: out, public: true})
		if locked, ok := errors.AsType[*sharing.LockedError](err); ok {
			return json.MarshalWrite(out, struct {
				ID  string  `json:"id"`
				KDF kdfView `json:"kdf"`
			}{id, newKDFView(locked.KDF)})
		}
		return err
	})
}

func (h shareHandlers) unlock(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Proof Bytes `json:"proof"`
	}
	if err := DecodeJSON(w, r, &in, DefaultBodyLimit); err != nil {
		return err
	}
	id := r.PathValue("id")
	if err := firstError(checkID("id", id), checkKey("proof", in.Proof)); err != nil {
		return err
	}
	succeeded, err := h.guesses.BeginLink(id, ClientIP(r))
	if err != nil {
		return authError(err)
	}
	access, err := h.sharing.Unlock(r.Context(), id, in.Proof)
	if err != nil {
		return err
	}
	succeeded()
	return WriteJSON(w, http.StatusOK, struct {
		Access Bytes `json:"access"`
	}{access})
}

func (h shareHandlers) publicChunk(w http.ResponseWriter, r *http.Request) error {
	c, ok := sharedChunk(r)
	if !ok {
		return NotFound("chunk not found")
	}
	f, size, err := h.sharing.OpenPublicChunk(r.Context(), c, linkAccess(r))
	if _, locked := errors.AsType[*sharing.LockedError](err); locked {
		return Unauthorized(err.Error())
	}
	return writeChunk(w, f, size, err)
}
