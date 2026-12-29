package devices

import (
	"bytes"
	"encoding/hex"
	"errors"
	"sort"
)

const (
	nodeIDLen     = 16
	nodeKeyLen    = 62
	nodeKeyRecord = nodeIDLen + nodeKeyLen
)

var errNodeKeyLen = errors.New("a node key envelope has the wrong length")

// NodeKeys holds sealed node keys in one block of memory whose size is known in advance.
type NodeKeys struct{ buf []byte }

func NewNodeKeys(count int) *NodeKeys { return &NodeKeys{make([]byte, 0, NodeKeysSize(count))} }

// NodeKeysSize returns how many bytes a list takes.
func NodeKeysSize(count int) int64 { return int64(count) * nodeKeyRecord }

// Add fails with ErrNodesChanged for a surplus node or an ID that no node can have.
func (k *NodeKeys) Add(id string, envelope []byte) error {
	if len(envelope) != nodeKeyLen {
		return errNodeKeyLen
	}
	raw, err := hex.DecodeString(id)
	if err != nil || len(raw) != nodeIDLen || len(k.buf) == cap(k.buf) {
		return ErrNodesChanged
	}
	k.buf = append(append(k.buf, raw...), envelope...)
	return nil
}

func (k *NodeKeys) Len() int { return len(k.buf) / nodeKeyRecord }

func (k *NodeKeys) record(i int) []byte { return k.buf[i*nodeKeyRecord:][:nodeKeyRecord] }

func (k *NodeKeys) id(i int) []byte { return k.record(i)[:nodeIDLen] }

func (k *NodeKeys) Less(i, j int) bool { return bytes.Compare(k.id(i), k.id(j)) < 0 }

func (k *NodeKeys) Swap(i, j int) {
	var tmp [nodeKeyRecord]byte
	copy(tmp[:], k.record(i))
	copy(k.record(i), k.record(j))
	copy(k.record(j), tmp[:])
}

// Repeated sorts the list and reports whether it names a node twice.
func (k *NodeKeys) Repeated() bool {
	sort.Sort(k)
	for i := 1; i < k.Len(); i++ {
		if bytes.Equal(k.id(i-1), k.id(i)) {
			return true
		}
	}
	return false
}

// each calls fn for every node until it fails.
func (k *NodeKeys) each(fn func(id string, envelope []byte) error) error {
	for i := range k.Len() {
		if err := fn(hex.EncodeToString(k.id(i)), k.record(i)[nodeIDLen:]); err != nil {
			return err
		}
	}
	return nil
}
