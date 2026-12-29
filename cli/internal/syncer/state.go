// Package syncer keeps a local and a remote folder equal without discarding anything it did not write itself.
package syncer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/store"
)

// Entry describes an item as both sides had it after the previous sync.
type Entry struct {
	Dir       bool       `json:"dir,omitempty"`
	NodeID    crypto.ID  `json:"node_id"`
	ContentID *crypto.ID `json:"content_id,omitempty"`
	Size      int64      `json:"size,omitempty"`
	Modified  int64      `json:"modified,omitempty"`
	Changed   int64      `json:"changed,omitempty"`
	Inode     uint64     `json:"inode,omitempty"`
	Birth     int64      `json:"birth,omitempty"`
}

type stateFile struct {
	Version  int              `json:"version"`
	UserID   crypto.ID        `json:"user_id"`
	Local    string           `json:"local"`
	RemoteID string           `json:"remote_id"`
	Entries  map[string]Entry `json:"entries"`
	// Replaced lists copies on their way to the trash by the ID of the original.
	Replaced map[crypto.ID]replacedCopy `json:"replaced,omitempty"`
	// TempOwner marks temporary files, so that those of other programs and configurations are left alone.
	TempOwner crypto.ID `json:"temp_owner"`
}

func hashName(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return "sync/" + hex.EncodeToString(h.Sum(nil)[:16])
}

func stateName(user crypto.ID, local, remoteID string) string {
	return hashName(user.String(), local, remoteID) + ".json"
}

func loadState(dir *store.Dir, user crypto.ID, local, remoteID string) (*stateFile, error) {
	name := stateName(user, local, remoteID)
	empty := &stateFile{Version: 1, UserID: user, Local: local, RemoteID: remoteID, Entries: map[string]Entry{}, Replaced: map[crypto.ID]replacedCopy{}}
	data, err := dir.ReadPrivate(name)
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return nil, err
	}
	var s stateFile
	if json.Unmarshal(data, &s) != nil || s.Version != 1 || s.UserID != user || s.Local != local || s.RemoteID != remoteID {
		return nil, fmt.Errorf("the sync state %s is damaged; delete it to compare both folders from scratch", dir.Path(name))
	}
	if s.Entries == nil {
		s.Entries = map[string]Entry{}
	}
	if s.Replaced == nil {
		s.Replaced = map[crypto.ID]replacedCopy{}
	}
	return &s, nil
}

func (s *stateFile) save(dir *store.Dir) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return dir.WritePrivate(stateName(s.UserID, s.Local, s.RemoteID), data)
}
