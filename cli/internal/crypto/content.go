package crypto

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
)

const (
	MinChunkSize     = 65536
	MaxChunkSize     = 16777216
	DefaultChunkSize = 4194304
	MaxChunks        = 1048576
	RecordOverhead   = sealOverhead

	contentVersion   = 1
	contentAlgorithm = 1
	manifestSize     = 56
)

type Hash = [sha256.Size]byte

func checkChunkSize(size uint32) error {
	if size < MinChunkSize || size > MaxChunkSize || size&(size-1) != 0 {
		return fmt.Errorf("%w: chunk size %d", ErrInvalidArgument, size)
	}
	return nil
}

func ChunkCount(plaintextSize uint64, chunkSize uint32) (uint32, error) {
	if err := checkChunkSize(chunkSize); err != nil {
		return 0, err
	}
	size := uint64(chunkSize)
	if plaintextSize > MaxChunks*size {
		return 0, fmt.Errorf("%w: content needs more than %d chunks", ErrInvalidArgument, MaxChunks)
	}
	return uint32((plaintextSize + size - 1) / size), nil
}

func chunkAAD(contentID ID, index, chunkSize uint32) []byte {
	aad := make([]byte, 0, 29)
	aad = append(aad, "PVC1"...)
	aad = append(aad, contentVersion)
	aad = append(aad, contentID[:]...)
	aad = binary.BigEndian.AppendUint32(aad, index)
	return binary.BigEndian.AppendUint32(aad, chunkSize)
}

func manifestAAD(contentID ID) []byte {
	aad := make([]byte, 0, 21)
	aad = append(aad, "PVM1"...)
	aad = append(aad, contentVersion)
	return append(aad, contentID[:]...)
}

// EncryptChunk returns a new record on every call; retries must resend the same record.
func EncryptChunk(contentKey Key, contentID ID, index, chunkSize uint32, plaintext []byte) ([]byte, error) {
	if err := checkChunkSize(chunkSize); err != nil {
		return nil, err
	}
	if index >= MaxChunks {
		return nil, fmt.Errorf("%w: chunk index %d", ErrInvalidArgument, index)
	}
	if len(plaintext) == 0 || uint64(len(plaintext)) > uint64(chunkSize) {
		return nil, fmt.Errorf("%w: chunk length %d", ErrInvalidArgument, len(plaintext))
	}
	return newAEAD(contentKey).Seal(nil, nil, plaintext, chunkAAD(contentID, index, chunkSize)), nil
}

// DecryptChunk opens one record; the whole content is only verified once the records root matches.
func DecryptChunk(contentKey Key, contentID ID, m Manifest, index uint32, record []byte) ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	if index >= m.ChunkCount {
		return nil, fmt.Errorf("%w: chunk index %d", ErrInvalidArgument, index)
	}
	if uint64(len(record)) != m.RecordSize(index) {
		return nil, fmt.Errorf("%w: chunk %d has the wrong length", ErrMalformed, index)
	}
	plaintext, err := openSealed(contentKey, chunkAAD(contentID, index, m.ChunkSize), record)
	if err != nil {
		return nil, fmt.Errorf("chunk %d: %w", index, err)
	}
	return plaintext, nil
}

func RecordHash(record []byte) Hash { return sha256.Sum256(record) }

func RecordsRoot(hashes []Hash) Hash {
	h := sha256.New()
	for i := range hashes {
		h.Write(hashes[i][:])
	}
	return Hash(h.Sum(nil))
}

type Manifest struct {
	ChunkSize     uint32
	ChunkCount    uint32
	PlaintextSize uint64
	Root          Hash
}

func NewManifest(plaintextSize uint64, chunkSize uint32, hashes []Hash) (Manifest, error) {
	m := Manifest{ChunkSize: chunkSize, PlaintextSize: plaintextSize, Root: RecordsRoot(hashes)}
	count, err := ChunkCount(plaintextSize, chunkSize)
	if err != nil {
		return Manifest{}, err
	}
	if uint64(len(hashes)) != uint64(count) {
		return Manifest{}, fmt.Errorf("%w: %d record hashes for %d chunks", ErrInvalidArgument, len(hashes), count)
	}
	m.ChunkCount = count
	return m, nil
}

func (m Manifest) validate() error {
	count, err := ChunkCount(m.PlaintextSize, m.ChunkSize)
	if err != nil {
		return err
	}
	if count != m.ChunkCount {
		return fmt.Errorf("%w: chunk count does not match the size", ErrInvalidArgument)
	}
	return nil
}

// RecordSize is the exact encrypted length of the record at index.
func (m Manifest) RecordSize(index uint32) uint64 {
	offset := uint64(index) * uint64(m.ChunkSize)
	return min(uint64(m.ChunkSize), m.PlaintextSize-min(offset, m.PlaintextSize)) + RecordOverhead
}

func (m Manifest) encode() []byte {
	b := make([]byte, 0, manifestSize)
	b = append(b, "PVM1"...)
	b = append(b, contentVersion, contentAlgorithm, 0, 0)
	b = binary.BigEndian.AppendUint32(b, m.ChunkSize)
	b = binary.BigEndian.AppendUint32(b, m.ChunkCount)
	b = binary.BigEndian.AppendUint64(b, m.PlaintextSize)
	return append(b, m.Root[:]...)
}

func decodeManifest(b []byte) (Manifest, error) {
	if len(b) < 6 || string(b[:4]) != "PVM1" {
		return Manifest{}, fmt.Errorf("%w: manifest header", ErrMalformed)
	}
	if b[4] != contentVersion {
		return Manifest{}, fmt.Errorf("%w: manifest version %d", ErrUnsupportedVersion, b[4])
	}
	if b[5] != contentAlgorithm {
		return Manifest{}, fmt.Errorf("%w: manifest algorithm %d", ErrUnsupportedAlgorithm, b[5])
	}
	if len(b) != manifestSize || b[6] != 0 || b[7] != 0 {
		return Manifest{}, fmt.Errorf("%w: manifest", ErrMalformed)
	}
	m := Manifest{
		ChunkSize:     binary.BigEndian.Uint32(b[8:]),
		ChunkCount:    binary.BigEndian.Uint32(b[12:]),
		PlaintextSize: binary.BigEndian.Uint64(b[16:]),
		Root:          Hash(b[24:]),
	}
	if err := m.validate(); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return m, nil
}

func SealManifest(contentKey Key, contentID ID, m Manifest) ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	return sealEnvelope(contentKey, manifestAAD(contentID), m.encode()), nil
}

// OpenManifest also rejects a manifest that disagrees with the values reported by the API.
func OpenManifest(contentKey Key, contentID ID, envelope []byte, apiChunkSize, apiChunkCount uint32) (Manifest, error) {
	plaintext, err := openEnvelope(contentKey, manifestAAD(contentID), envelope)
	if err != nil {
		return Manifest{}, err
	}
	m, err := decodeManifest(plaintext)
	if err != nil {
		return Manifest{}, err
	}
	if m.ChunkSize != apiChunkSize || m.ChunkCount != apiChunkCount {
		return Manifest{}, ErrManifestMismatch
	}
	return m, nil
}

// EncryptStream passes each record to emit in order and returns the manifest to seal.
func EncryptStream(contentKey Key, contentID ID, chunkSize uint32, src io.Reader, emit func(index uint32, record []byte) error) (Manifest, error) {
	if err := checkChunkSize(chunkSize); err != nil {
		return Manifest{}, err
	}
	var hashes []Hash
	var size uint64
	buf := make([]byte, chunkSize)
	for index := uint32(0); ; index++ {
		n, err := io.ReadFull(src, buf)
		if err == io.EOF {
			break
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return Manifest{}, err
		}
		record, sealErr := EncryptChunk(contentKey, contentID, index, chunkSize, buf[:n])
		if sealErr != nil {
			return Manifest{}, sealErr
		}
		if emitErr := emit(index, record); emitErr != nil {
			return Manifest{}, emitErr
		}
		hashes = append(hashes, RecordHash(record))
		size += uint64(n)
		if err == io.ErrUnexpectedEOF {
			break
		}
	}
	return NewManifest(size, chunkSize, hashes)
}

// DecryptStream writes to dst as it goes; the output must be discarded unless it returns nil.
func DecryptStream(contentKey Key, contentID ID, m Manifest, fetch func(index uint32) ([]byte, error), dst io.Writer) error {
	if err := m.validate(); err != nil {
		return err
	}
	root := sha256.New()
	for index := uint32(0); index < m.ChunkCount; index++ {
		record, err := fetch(index)
		// Only a bare io.EOF ends the records; a dropped connection wraps the same error.
		if err == io.EOF {
			return fmt.Errorf("%w: %d", ErrMissingChunk, index)
		}
		if err != nil {
			return fmt.Errorf("fetching chunk %d: %w", index, err)
		}
		hash := RecordHash(record)
		root.Write(hash[:])
		plaintext, err := DecryptChunk(contentKey, contentID, m, index, record)
		if err != nil {
			return err
		}
		if _, err := dst.Write(plaintext); err != nil {
			return err
		}
	}
	if Hash(root.Sum(nil)) != m.Root {
		return ErrRootMismatch
	}
	return nil
}
