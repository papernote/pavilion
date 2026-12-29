package remote

import (
	"context"
	"errors"
	"io"

	"pavilion/cli/internal/crypto"
)

func openContent(n *Node) (crypto.Key, crypto.Manifest, error) {
	if n.Err != nil {
		return crypto.Key{}, crypto.Manifest{}, n.Err
	}
	c := n.Content
	if c == nil {
		return crypto.Key{}, crypto.Manifest{}, errors.New("a folder has no content")
	}
	key, err := crypto.OpenKey(n.key, crypto.ContentKeyContext(n.ID, c.ID), c.KeyEnvelope)
	if err != nil {
		return crypto.Key{}, crypto.Manifest{}, err
	}
	m, err := crypto.OpenManifest(key, c.ID, c.ManifestEnvelope, c.ChunkSize, c.ChunkCount)
	return key, m, err
}

// WriteContent decrypts a file to w; the output must be discarded unless it returns nil.
func (s *Session) WriteContent(ctx context.Context, n *Node, w io.Writer) error {
	key, m, err := openContent(n)
	if err != nil {
		return err
	}
	ahead := newReadAhead(ctx, m.ChunkCount, parallel(downloadWindow, m.ChunkSize, m.ChunkCount), func(ctx context.Context, index uint32) ([]byte, error) {
		return s.Client.Chunk(ctx, n.ID, n.Content.ID, index, m.RecordSize(index))
	})
	defer ahead.stop()
	// DecryptStream asks for every index once and in order.
	return crypto.DecryptStream(key, n.Content.ID, m, func(uint32) ([]byte, error) { return ahead.next() }, w)
}

// PlaintextSize is the authenticated size from the manifest.
func (n *Node) PlaintextSize() (int64, error) {
	_, m, err := openContent(n)
	return int64(m.PlaintextSize), err
}
