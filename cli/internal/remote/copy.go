package remote

import (
	"context"
	"errors"
	"fmt"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
)

// CopyFile stores the current content of n under a new node key in the same folder.
func (s *Session) CopyFile(ctx context.Context, n *Node, id crypto.ID, name string) error {
	if err := CheckNewName(name); err != nil {
		return err
	}
	contentKey, _, err := openContent(n)
	if err != nil {
		return err
	}
	key := crypto.NewKey()
	keyEnvelope, err := crypto.SealKey(s.wrapKey, crypto.NodeKeyContext(s.Me.User.ID, id), key)
	if err != nil {
		return err
	}
	contentKeyEnvelope, err := crypto.SealKey(key, crypto.ContentKeyContext(id, n.Content.ID), contentKey)
	if err != nil {
		return err
	}
	meta := *n.Meta
	meta.Name = name
	sealed, err := crypto.SealMetadata(key, id, &meta)
	if err != nil {
		return err
	}
	out, err := s.Client.Copy(ctx, n.ID, api.NewCopy{
		ID: id, ParentID: n.ParentID, ContentID: n.Content.ID, VaultVersion: s.vaultVersion,
		KeyEnvelope: keyEnvelope, MetaEnvelope: sealed, ContentKeyEnvelope: contentKeyEnvelope,
	})
	if api.IsCode(err, "conflict") || isMissing(err) {
		return fmt.Errorf("%w (%v)", ErrRemoteChanged, err)
	}
	if err != nil {
		return err
	}
	if out.ID != id || out.Content == nil || out.Content.ID != n.Content.ID {
		return errors.New("the server created a different copy than requested")
	}
	return nil
}
