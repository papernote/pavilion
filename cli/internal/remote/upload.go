package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"slices"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

// errStale means that an upload cannot be continued and must restart with a new content ID.
var errStale = errors.New("the unfinished upload cannot be continued")

// Target says where an upload goes: a new file in Parent, or new content for Replace.
type Target struct {
	Parent  *Node
	Name    string
	Replace *Node
	// BeforeCommit runs once all data is on the server; an error stops the upload, which can be resumed.
	BeforeCommit func(context.Context) error
}

// Upload streams f to the server, resuming an earlier attempt of the same source and target.
func (s *Session) Upload(ctx context.Context, f *os.File, source string, t Target) (*Node, fs.FileInfo, error) {
	if t.Replace == nil {
		if err := CheckNewName(t.Name); err != nil {
			return nil, nil, err
		}
	} else if t.Replace.Err != nil {
		return nil, nil, t.Replace.Err
	}
	removeStaleJournals(s.Dir)
	n, info, err := s.uploadOnce(ctx, f, source, t)
	if errors.Is(err, errStale) {
		n, info, err = s.uploadOnce(ctx, f, source, t)
	}
	return n, info, err
}

func (s *Session) uploadOnce(ctx context.Context, f *os.File, source string, t Target) (*Node, fs.FileInfo, error) {
	info, err := s.settled(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	target := []string{"new", "root", t.Name}
	if t.Replace != nil {
		target = []string{"replace", t.Replace.ID.String()}
	} else if t.Parent != nil {
		target[1] = t.Parent.ID.String()
	}
	j, err := openJournal(s.Dir, journalName(append(target, s.Me.User.ID.String(), source)...))
	if err != nil {
		return nil, nil, err
	}
	defer j.close()

	u, done, err := s.resume(ctx, j, info, t)
	if err != nil {
		return nil, nil, err
	}
	if done != nil {
		j.finish()
		return done, info, nil
	}
	if u == nil {
		if u, err = s.begin(ctx, j, info, t); err != nil {
			return nil, nil, err
		}
	}
	manifest, err := s.sendChunks(ctx, f, j, u)
	if err != nil {
		if errors.Is(err, ErrSourceChanged) || errors.Is(err, errStale) {
			s.abandon(ctx, j)
		}
		return nil, nil, err
	}
	if t.BeforeCommit != nil {
		if err := t.BeforeCommit(ctx); err != nil {
			return nil, nil, err
		}
	}
	n, err := s.commit(ctx, info, t, u, manifest)
	if err != nil {
		if errors.Is(err, errStale) || errors.Is(err, ErrRemoteChanged) {
			s.abandon(ctx, j)
		}
		return nil, nil, err
	}
	j.finish()
	return n, info, nil
}

// settled waits until a write after this point would change the modification time.
func (s *Session) settled(ctx context.Context, f *os.File) (fs.FileInfo, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if age := time.Since(info.ModTime()); age >= 0 && age < s.Settle {
		if err := s.Sleep(ctx, s.Settle-age); err != nil {
			return nil, err
		}
		return f.Stat()
	}
	return info, nil
}

func isMissing(err error) bool { return api.IsCode(err, "not_found") || api.IsCode(err, "gone") }

type upload struct {
	header     *uploadHeader
	nodeKey    crypto.Key
	contentKey crypto.Key
	count      uint32
	received   map[uint32]bool
}

// resume returns nil when a new upload is needed, and a node when the earlier commit had succeeded.
func (s *Session) resume(ctx context.Context, j *journal, info fs.FileInfo, t Target) (*upload, *Node, error) {
	h := j.header
	if h == nil {
		return nil, nil, nil
	}
	u, err := s.openUpload(h, info, t)
	if err != nil {
		s.abandon(ctx, j)
		return nil, nil, nil
	}
	state, err := s.Client.Upload(ctx, h.ContentID)
	if isMissing(err) {
		n, err := s.NodeByID(ctx, h.NodeID)
		if err == nil && n.TrashedAt == nil && n.Content != nil && n.Content.ID == h.ContentID {
			return nil, n, nil
		}
		if err != nil && !isMissing(err) {
			return nil, nil, err
		}
		return nil, nil, j.reset()
	}
	if err != nil {
		return nil, nil, err
	}
	if state.NodeID != h.NodeID || state.ChunkSize != h.ChunkSize || state.ChunkCount != u.count {
		s.abandon(ctx, j)
		return nil, nil, nil
	}
	for _, i := range state.Received {
		u.received[i] = true
	}
	return u, nil, nil
}

func (s *Session) openUpload(h *uploadHeader, info fs.FileInfo, t Target) (*upload, error) {
	if h.UserID != s.Me.User.ID || h.VaultVersion != s.vaultVersion ||
		!h.sameSource(info) ||
		(t.Replace != nil && t.Replace.ID != h.NodeID) {
		return nil, errStale
	}
	count, err := crypto.ChunkCount(uint64(h.SourceSize), h.ChunkSize)
	if err != nil {
		return nil, err
	}
	u := &upload{header: h, count: count, received: map[uint32]bool{}}
	if u.nodeKey, err = crypto.OpenKey(s.wrapKey, crypto.NodeKeyContext(h.UserID, h.NodeID), h.KeyEnvelope); err != nil {
		return nil, err
	}
	if t.Replace != nil && u.nodeKey != t.Replace.key {
		return nil, errStale
	}
	u.contentKey, err = crypto.OpenKey(u.nodeKey, crypto.ContentKeyContext(h.NodeID, h.ContentID), h.ContentKeyEnvelope)
	return u, err
}

func (s *Session) begin(ctx context.Context, j *journal, info fs.FileInfo, t Target) (*upload, error) {
	h := &uploadHeader{
		UserID: s.Me.User.ID, ContentID: crypto.NewID(), NodeID: crypto.NewID(), VaultVersion: s.vaultVersion,
		ChunkSize: crypto.DefaultChunkSize,
	}
	h.setSource(info)
	for h.ChunkSize < crypto.MaxChunkSize && uint64(h.SourceSize) > crypto.MaxChunks*uint64(h.ChunkSize) {
		h.ChunkSize *= 2
	}
	parent := parentID(t.Parent)
	nodeKey, contentKey := crypto.NewKey(), crypto.NewKey()
	if t.Replace != nil {
		h.NodeID, nodeKey, parent = t.Replace.ID, t.Replace.key, t.Replace.ParentID
	}
	var err error
	if h.KeyEnvelope, err = crypto.SealKey(s.wrapKey, crypto.NodeKeyContext(h.UserID, h.NodeID), nodeKey); err != nil {
		return nil, err
	}
	if h.ContentKeyEnvelope, err = crypto.SealKey(nodeKey, crypto.ContentKeyContext(h.NodeID, h.ContentID), contentKey); err != nil {
		return nil, err
	}
	u, err := s.openUpload(h, info, t)
	if err != nil {
		return nil, err
	}
	if err := j.start(h); err != nil {
		return nil, err
	}
	err = s.Client.StartUpload(ctx, api.NewUpload{
		ContentID: h.ContentID, NodeID: h.NodeID, ParentID: parent, ChunkSize: h.ChunkSize, ChunkCount: u.count,
		EncryptedSize: h.SourceSize + int64(u.count)*crypto.RecordOverhead,
	})
	if _, refused := errors.AsType[*api.Error](err); refused {
		j.reset()
	}
	return u, err
}

func (s *Session) sendChunks(ctx context.Context, f *os.File, j *journal, u *upload) (crypto.Manifest, error) {
	h := u.header
	hashes := make([]crypto.Hash, u.count)
	buf := make([]byte, min(int64(h.ChunkSize), h.SourceSize))
	for i := range u.count {
		if hash, ok := j.hashes[i]; ok {
			if u.received[i] {
				hashes[i] = hash
				continue
			}
			if err := j.invalidate(i); err != nil {
				return crypto.Manifest{}, err
			}
		}
		offset := int64(i) * int64(h.ChunkSize)
		chunk := buf[:min(int64(h.ChunkSize), h.SourceSize-offset)]
		if n, err := f.ReadAt(chunk, offset); n < len(chunk) {
			if errors.Is(err, io.EOF) {
				return crypto.Manifest{}, ErrSourceChanged
			}
			return crypto.Manifest{}, err
		}
		record, err := crypto.EncryptChunk(u.contentKey, h.ContentID, i, h.ChunkSize, chunk)
		if err != nil {
			return crypto.Manifest{}, err
		}
		if err := s.Client.PutChunk(ctx, h.ContentID, i, record); err != nil {
			if isMissing(err) {
				return crypto.Manifest{}, fmt.Errorf("%w: %w", errStale, err)
			}
			return crypto.Manifest{}, err
		}
		hashes[i] = crypto.RecordHash(record)
		if err := j.acknowledge(i, hashes[i]); err != nil {
			return crypto.Manifest{}, err
		}
	}
	now, err := f.Stat()
	if err != nil {
		return crypto.Manifest{}, err
	}
	if !h.sameSource(now) {
		return crypto.Manifest{}, ErrSourceChanged
	}
	return crypto.NewManifest(uint64(h.SourceSize), h.ChunkSize, hashes)
}

func (s *Session) commit(ctx context.Context, info fs.FileInfo, t Target, u *upload, m crypto.Manifest) (*Node, error) {
	h := u.header
	manifest, err := crypto.SealManifest(u.contentKey, h.ContentID, m)
	if err != nil {
		return nil, err
	}
	in := api.Commit{RecordsRoot: m.Root[:], ContentKeyEnvelope: h.ContentKeyEnvelope, ManifestEnvelope: manifest}
	var meta *crypto.Metadata
	if t.Replace != nil {
		updated := *t.Replace.Meta
		size, modified := info.Size(), info.ModTime().UnixMilli()
		updated.Size, updated.Modified = &size, &modified
		meta, in.Revision = &updated, t.Replace.Revision
	} else {
		meta = crypto.NewFileMetadata(t.Name, mimeType(t.Name), info.Size(), info.ModTime().UnixMilli(), "")
		in.KeyEnvelope, in.VaultVersion = h.KeyEnvelope, h.VaultVersion
	}
	if in.MetaEnvelope, err = crypto.SealMetadata(u.nodeKey, h.NodeID, meta); err != nil {
		return nil, err
	}
	n, err := s.Client.CommitUpload(ctx, h.ContentID, in)
	if api.IsCode(err, "conflict") || isMissing(err) {
		return nil, s.explainConflict(ctx, t, err)
	}
	if err != nil {
		return nil, err
	}
	if n.ID != h.NodeID || n.Content == nil || n.Content.ID != h.ContentID {
		return nil, errors.New("the server committed something else than requested")
	}
	return s.decrypt(*n), nil
}

// explainConflict decides whether a refused commit is worth restarting.
func (s *Session) explainConflict(ctx context.Context, t Target, cause error) error {
	if t.Replace != nil {
		n, err := s.Client.Node(ctx, t.Replace.ID)
		if isMissing(err) || (err == nil && n.Revision != t.Replace.Revision) {
			return ErrRemoteChanged
		}
		if err != nil {
			return err
		}
	}
	return fmt.Errorf("%w: %w", errStale, cause)
}

// abandon frees the reserved quota; the server expires the upload if this fails.
func (s *Session) abandon(ctx context.Context, j *journal) {
	if j.header != nil {
		s.Client.AbortUpload(ctx, j.header.ContentID)
	}
	j.reset()
}

func mimeType(name string) string {
	known := []string{".md", "text/markdown", ".txt", "text/plain", ".heic", "image/heic", ".mkv", "video/x-matroska"}
	ext := path.Ext(name)
	if i := slices.Index(known, ext); i >= 0 && ext != "" {
		return known[i+1]
	}
	if t, _, err := mime.ParseMediaType(mime.TypeByExtension(ext)); err == nil {
		return t
	}
	return "application/octet-stream"
}
