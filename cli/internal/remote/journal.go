package remote

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/localfs"
	"pavilion/cli/internal/store"
)

// journalVersion 1 lacked the file identity, so such uploads start again.
const journalVersion = 2

// journalMaxAge exceeds the server's 7 day upload expiry.
const journalMaxAge = 8 * 24 * time.Hour

// uploadHeader is everything needed to continue an upload; both keys stay sealed.
type uploadHeader struct {
	Version            int       `json:"version"`
	UserID             crypto.ID `json:"user_id"`
	ContentID          crypto.ID `json:"content_id"`
	NodeID             crypto.ID `json:"node_id"`
	VaultVersion       uint64    `json:"vault_version"`
	ChunkSize          uint32    `json:"chunk_size"`
	SourceSize         int64     `json:"source_size"`
	SourceModified     int64     `json:"source_modified"`
	SourceInode        uint64    `json:"source_inode"`
	SourceChanged      int64     `json:"source_changed"`
	KeyEnvelope        api.Bytes `json:"key_envelope"`
	ContentKeyEnvelope api.Bytes `json:"content_key_envelope"`
}

func (h *uploadHeader) setSource(info fs.FileInfo) {
	h.SourceSize, h.SourceModified = info.Size(), info.ModTime().UnixNano()
	h.SourceInode, h.SourceChanged = localfs.Inode(info), localfs.ChangeTime(info)
}

func (h *uploadHeader) sameSource(info fs.FileInfo) bool {
	var now uploadHeader
	now.setSource(info)
	return h.SourceSize == now.SourceSize && h.SourceModified == now.SourceModified &&
		h.SourceInode == now.SourceInode && h.SourceChanged == now.SourceChanged
}

// journal is a header line followed by one line per acknowledged record, so progress is saved by appending.
type journal struct {
	f      *os.File
	header *uploadHeader
	hashes map[uint32]crypto.Hash
}

func journalName(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return "uploads/" + hex.EncodeToString(h.Sum(nil)[:16])
}

func openJournal(dir *store.Dir, name string) (*journal, error) {
	f, err := os.OpenFile(dir.Path(name), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if err := store.LockFile(f); err != nil {
		f.Close()
		if errors.Is(err, store.ErrLocked) {
			return nil, ErrUploadIsActive
		}
		return nil, err
	}
	j := &journal{f: f}
	if err := j.load(); err != nil {
		f.Close()
		return nil, err
	}
	return j, nil
}

func (j *journal) load() error {
	j.header, j.hashes = nil, map[uint32]crypto.Hash{}
	r := bufio.NewReader(j.f)
	line, err := r.ReadBytes('\n')
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	var header uploadHeader
	if json.Unmarshal(line, &header) != nil || header.Version != journalVersion {
		return nil
	}
	j.header = &header
	for {
		line, err := r.ReadString('\n')
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		index, hash, _ := strings.Cut(strings.TrimSpace(line), " ")
		i, err := strconv.ParseUint(index, 10, 32)
		if err != nil {
			continue
		}
		delete(j.hashes, uint32(i))
		if b, err := hex.DecodeString(hash); err == nil && len(b) == sha256.Size {
			j.hashes[uint32(i)] = crypto.Hash(b)
		}
	}
}

func (j *journal) start(h *uploadHeader) error {
	h.Version = journalVersion
	line, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if err := j.f.Truncate(0); err != nil {
		return err
	}
	if _, err := j.f.Write(append(line, '\n')); err != nil {
		return err
	}
	j.header, j.hashes = h, map[uint32]crypto.Hash{}
	return j.f.Sync()
}

func (j *journal) acknowledge(index uint32, hash crypto.Hash) error {
	j.hashes[index] = hash
	_, err := fmt.Fprintf(j.f, "%d %x\n", index, hash)
	return err
}

// invalidate must reach the file before a record is replaced, or a crash would leave the old hash behind.
func (j *journal) invalidate(index uint32) error {
	delete(j.hashes, index)
	_, err := fmt.Fprintf(j.f, "%d -\n", index)
	return err
}

func (j *journal) reset() error {
	j.header, j.hashes = nil, map[uint32]crypto.Hash{}
	return j.f.Truncate(0)
}

func (j *journal) finish() {
	j.reset()
	name := j.f.Name()
	j.f.Close()
	os.Remove(name)
}

func (j *journal) close() { j.f.Close() }

// PendingUploads counts uploads that can be resumed.
func PendingUploads(dir *store.Dir) int {
	files, _ := filepath.Glob(dir.Path("uploads/*"))
	count := 0
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && info.Size() > 0 {
			count++
		}
	}
	return count
}

func removeStaleJournals(dir *store.Dir) {
	files, _ := filepath.Glob(dir.Path("uploads/*"))
	for _, name := range files {
		if info, err := os.Stat(name); err == nil && time.Since(info.ModTime()) > journalMaxAge {
			os.Remove(name)
		}
	}
}
