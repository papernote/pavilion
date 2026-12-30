package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/bits"
	"os"

	"pavilion/server/internal/storage"
)

const (
	minChunkSize = 1 << 16
	maxChunkSize = 1 << 24
	maxChunks    = 1 << 20
	// recordOverhead is the nonce and tag around each encrypted chunk.
	recordOverhead = 12 + 16
)

// Layout describes how a content is split into encrypted records.
type Layout struct {
	EncryptedSize int64
	ChunkSize     int64
	ChunkCount    int64
}

func (l Layout) Validate() error {
	if l.ChunkSize < minChunkSize || l.ChunkSize > maxChunkSize || bits.OnesCount64(uint64(l.ChunkSize)) != 1 {
		return Errorf(Invalid, "chunk_size must be a power of two from 65536 to 16777216")
	}
	if l.ChunkCount < 0 || l.ChunkCount > maxChunks {
		return Errorf(Invalid, "chunk_count must be from 0 to 1048576")
	}
	if l.ChunkCount == 0 {
		if l.EncryptedSize != 0 {
			return Errorf(Invalid, "encrypted_size must be 0 for an empty file")
		}
		return nil
	}
	if last := l.lastRecord(); last <= recordOverhead || last > l.ChunkSize+recordOverhead {
		return Errorf(Invalid, "encrypted_size does not match chunk_size and chunk_count")
	}
	return nil
}

func (l Layout) lastRecord() int64 {
	return l.EncryptedSize - (l.ChunkCount-1)*(l.ChunkSize+recordOverhead)
}

// RecordSize returns the exact record length for index, or false when the index is out of range.
func (l Layout) RecordSize(index int64) (int64, bool) {
	if index < 0 || index >= l.ChunkCount {
		return 0, false
	}
	if index == l.ChunkCount-1 {
		return l.lastRecord(), true
	}
	return l.ChunkSize + recordOverhead, true
}

// RecordSizes returns the lengths of all records in order.
func (l Layout) RecordSizes() []int64 {
	sizes := make([]int64, l.ChunkCount)
	for i := range sizes {
		sizes[i], _ = l.RecordSize(int64(i))
	}
	return sizes
}

// PlaintextSize returns the size of the file before encryption.
func (l Layout) PlaintextSize() int64 {
	return l.EncryptedSize - l.ChunkCount*recordOverhead
}

// BlockSize is the length of every block of a safe, which holds 1 MiB of plaintext.
const BlockSize = 1<<20 + recordOverhead

// BlockLayout describes a block of a safe as an object with one record.
var BlockLayout = Layout{EncryptedSize: BlockSize, ChunkSize: 1 << 20, ChunkCount: 1}

type Content struct {
	ID string
	Layout
	KeyEnvelope      []byte
	ManifestEnvelope []byte
}

// OpenChunk opens a record of the content that lookup authorizes.
func OpenChunk(ctx context.Context, store *storage.Store, log *slog.Logger, index int64, lookup func(context.Context) (Content, error)) (*os.File, int64, error) {
	c, err := lookup(ctx)
	if err != nil {
		return nil, 0, err
	}
	want, ok := c.RecordSize(index)
	if !ok {
		return nil, 0, Errorf(NotFound, "chunk not found")
	}
	f, size, err := store.OpenChunk(c.ID, int(index))
	if errors.Is(err, storage.ErrNotFound) {
		// The content may have been replaced since the lookup, which is not a storage failure.
		if _, err := lookup(ctx); err != nil {
			return nil, 0, err
		}
		if store.FirstMiss(c.ID) {
			log.Error("the contents of a file are missing from storage_path", "content_id", c.ID, "chunk", index)
		}
		return nil, 0, Errorf(Gone, "the server no longer has the contents of this file")
	}
	if err != nil {
		return nil, 0, fmt.Errorf("content %s chunk %d: %w", c.ID, index, err)
	}
	if size != want {
		f.Close()
		return nil, 0, fmt.Errorf("content %s chunk %d has %d bytes instead of %d", c.ID, index, size, want)
	}
	return f, size, nil
}

// TrackedReader tells a broken connection apart from a failing disk.
type TrackedReader struct {
	Source io.Reader
	Err    error
}

func (t *TrackedReader) Read(p []byte) (int, error) {
	n, err := t.Source.Read(p)
	if err != nil && err != io.EOF {
		t.Err = err
	}
	return n, err
}
