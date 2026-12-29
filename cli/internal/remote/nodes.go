package remote

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"pavilion/cli/internal/api"
	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/term"
)

// Node is a file or folder with its opened key and metadata, or the reason they could not be opened.
type Node struct {
	api.Node
	Meta *crypto.Metadata
	Err  error

	key crypto.Key
}

func (n *Node) IsDir() bool { return n.Kind == api.KindFolder }

// Name is only for display when Err is set.
func (n *Node) Name() string {
	if n.Err != nil {
		return "[unreadable " + n.ID.String() + "]"
	}
	return n.Meta.Name
}

type NotFoundError struct{ Path string }

func (e *NotFoundError) Error() string { return term.Clean(e.Path) + " does not exist" }

// AmbiguousError reports siblings with the same name, which only their IDs can tell apart.
type AmbiguousError struct {
	Path string
	IDs  []crypto.ID
}

func (e *AmbiguousError) Error() string {
	var ids []string
	for _, id := range e.IDs {
		ids = append(ids, "id:"+id.String())
	}
	return fmt.Sprintf("%s is ambiguous; use one of %s", term.Clean(e.Path), strings.Join(ids, ", "))
}

func (s *Session) decrypt(n api.Node) *Node {
	out := &Node{Node: n}
	if (n.Kind == api.KindFile) != (n.Content != nil) || (n.Kind != api.KindFile && n.Kind != api.KindFolder) {
		out.Err = errors.New("the server sent an inconsistent item")
		return out
	}
	out.key, out.Err = crypto.OpenKey(s.wrapKey, crypto.NodeKeyContext(s.Me.User.ID, n.ID), n.KeyEnvelope)
	if out.Err == nil {
		out.Meta, out.Err = crypto.OpenMetadata(out.key, n.ID, n.MetaEnvelope)
	}
	return out
}

func parentID(n *Node) *crypto.ID {
	if n == nil {
		return nil
	}
	return &n.ID
}

func sameParent(a, b *crypto.ID) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// Children lists a folder; a nil folder is the root.
func (s *Session) Children(ctx context.Context, folder *Node) ([]*Node, error) {
	nodes, err := s.Client.Children(ctx, parentID(folder))
	if err != nil {
		return nil, err
	}
	var out []*Node
	seen := map[crypto.ID]bool{}
	for _, n := range nodes {
		if !sameParent(n.ParentID, parentID(folder)) || seen[n.ID] {
			return nil, errors.New("the server sent an inconsistent folder listing")
		}
		seen[n.ID] = true
		if n.TrashedAt == nil {
			out = append(out, s.decrypt(n))
		}
	}
	return out, nil
}

// Tree is a snapshot of everything outside the trash.
type Tree struct {
	children map[crypto.ID][]*Node
	byID     map[crypto.ID]*Node
}

// Get returns nil for an item that is missing or in the trash.
func (t *Tree) Get(id crypto.ID) *Node { return t.byID[id] }

// IsLive reports whether neither the item nor a folder above it is missing or in the trash.
func (t *Tree) IsLive(id crypto.ID) bool {
	n := t.byID[id]
	for n != nil && n.ParentID != nil {
		n = t.byID[*n.ParentID]
	}
	return n != nil
}

// Below lists a folder of the snapshot; nil is the root.
func (t *Tree) Below(folder *Node) []*Node {
	if folder == nil {
		return t.children[crypto.ID{}]
	}
	return t.children[folder.ID]
}

func hasCycle(nodes []api.Node) bool {
	parents := map[crypto.ID]*crypto.ID{}
	for _, n := range nodes {
		parents[n.ID] = n.ParentID
	}
	// The value is the walk that visited the node, so meeting the own walk again means a cycle.
	visited := map[crypto.ID]int{}
	for walk, n := range nodes {
		for at := &n.ID; at != nil; at = parents[*at] {
			if seen, ok := visited[*at]; ok {
				if seen == walk {
					return true
				}
				break
			}
			visited[*at] = walk
		}
	}
	return false
}

func (s *Session) Tree(ctx context.Context) (*Tree, error) {
	nodes, err := s.Client.AllNodes(ctx)
	if err != nil {
		return nil, err
	}
	if hasCycle(nodes) {
		return nil, errors.New("the server sent an inconsistent file listing")
	}
	t := &Tree{children: map[crypto.ID][]*Node{}, byID: map[crypto.ID]*Node{}}
	seen := map[crypto.ID]bool{{}: true}
	for _, n := range nodes {
		if seen[n.ID] {
			return nil, errors.New("the server sent an inconsistent file listing")
		}
		seen[n.ID] = true
		if n.TrashedAt != nil {
			continue
		}
		parent := crypto.ID{}
		if n.ParentID != nil {
			parent = *n.ParentID
		}
		t.byID[n.ID] = s.decrypt(n)
		t.children[parent] = append(t.children[parent], t.byID[n.ID])
	}
	return t, nil
}

// IsLive asks the server for the item and all folders above it, because only the trashed one of them is marked.
func (s *Session) IsLive(ctx context.Context, id crypto.ID) (bool, error) {
	for seen := map[crypto.ID]bool{}; !seen[id]; {
		seen[id] = true
		n, err := s.Client.Node(ctx, id)
		if isMissing(err) {
			return false, nil
		}
		if err != nil || n.TrashedAt != nil {
			return false, err
		}
		if n.ParentID == nil {
			return true, nil
		}
		id = *n.ParentID
	}
	return false, errors.New("the server sent an inconsistent file listing")
}

func (s *Session) NodeByID(ctx context.Context, id crypto.ID) (*Node, error) {
	n, err := s.Client.Node(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.decrypt(*n), nil
}

// Find returns the only child with that exact name.
func Find(children []*Node, path, name string) (*Node, error) {
	var found []*Node
	for _, n := range children {
		if n.Err == nil && n.Meta.Name == name {
			found = append(found, n)
		}
	}
	switch len(found) {
	case 0:
		return nil, &NotFoundError{path}
	case 1:
		return found[0], nil
	}
	e := &AmbiguousError{Path: path}
	for _, n := range found {
		e.IDs = append(e.IDs, n.ID)
	}
	return nil, e
}

// SplitPath accepts /a/b and id:<hex>/b; start is nil for paths from the root.
func SplitPath(path string) (start *crypto.ID, names []string, err error) {
	rest := path
	if after, ok := strings.CutPrefix(path, "id:"); ok {
		var hexID string
		hexID, rest, _ = strings.Cut(after, "/")
		id, err := crypto.ParseID(hexID)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: the ID must be 32 lowercase hex characters", term.Clean(path))
		}
		start = &id
	} else if !strings.HasPrefix(path, "/") {
		return nil, nil, fmt.Errorf("remote path %q must start with / or id:", term.Clean(path))
	}
	for part := range strings.SplitSeq(rest, "/") {
		switch part {
		case "":
		case ".", "..":
			return nil, nil, fmt.Errorf("remote path %q must not contain . or ..", term.Clean(path))
		default:
			names = append(names, part)
		}
	}
	return start, names, nil
}

// Resolve follows a remote path; the root is returned as nil.
func (s *Session) Resolve(ctx context.Context, path string) (*Node, error) {
	start, names, err := SplitPath(path)
	if err != nil {
		return nil, err
	}
	return s.walk(ctx, start, names, path)
}

// ResolveParent resolves everything except the last component, which may not exist yet.
func (s *Session) ResolveParent(ctx context.Context, path string) (*Node, string, error) {
	start, names, err := SplitPath(path)
	if err != nil {
		return nil, "", err
	}
	if len(names) == 0 {
		return nil, "", fmt.Errorf("%s does not name a new item", term.Clean(path))
	}
	last := len(names) - 1
	parent, err := s.walk(ctx, start, names[:last], path)
	if err == nil && parent != nil && !parent.IsDir() {
		err = &NotFoundError{path}
	}
	return parent, names[last], err
}

func (s *Session) walk(ctx context.Context, start *crypto.ID, names []string, path string) (*Node, error) {
	var at *Node
	if start != nil {
		n, err := s.NodeByID(ctx, *start)
		if err != nil {
			return nil, err
		}
		at = n
	}
	for _, name := range names {
		if at != nil && !at.IsDir() {
			return nil, &NotFoundError{path}
		}
		children, err := s.Children(ctx, at)
		if err != nil {
			return nil, err
		}
		if at, err = Find(children, path, name); err != nil {
			return nil, err
		}
	}
	return at, nil
}

// CheckNewName applies the rules for names this client writes.
func CheckNewName(name string) error {
	if crypto.CheckDiskName(name) != nil || !utf8.ValidString(name) || utf8.RuneCountInString(name) > crypto.MaxNameLength {
		return fmt.Errorf("%q is not a valid name", term.Clean(name))
	}
	return nil
}

func (s *Session) CreateFolder(ctx context.Context, parent *Node, name string) (*Node, error) {
	if err := CheckNewName(name); err != nil {
		return nil, err
	}
	id, key := crypto.NewID(), crypto.NewKey()
	keyEnvelope, err := crypto.SealKey(s.wrapKey, crypto.NodeKeyContext(s.Me.User.ID, id), key)
	if err != nil {
		return nil, err
	}
	meta, err := crypto.SealMetadata(key, id, crypto.NewFolderMetadata(name))
	if err != nil {
		return nil, err
	}
	n, err := s.Client.CreateFolder(ctx, api.NewFolder{
		ID: id, ParentID: parentID(parent), VaultVersion: s.vaultVersion, KeyEnvelope: keyEnvelope, MetaEnvelope: meta,
	})
	if err != nil {
		return nil, err
	}
	if n.ID != id {
		return nil, errors.New("the server created a different folder than requested")
	}
	return s.decrypt(*n), nil
}

// Rename changes the name and, when move is set, the parent; a nil parent is the root.
func (s *Session) Rename(ctx context.Context, n *Node, name string, move bool, parent *Node) (*Node, error) {
	if n.Err != nil {
		return nil, n.Err
	}
	if err := CheckNewName(name); err != nil {
		return nil, err
	}
	meta := *n.Meta
	meta.Name = name
	sealed, err := crypto.SealMetadata(n.key, n.ID, &meta)
	if err != nil {
		return nil, err
	}
	updated, err := s.Client.Update(ctx, n.ID, n.Revision, sealed, move, parentID(parent))
	if api.IsCode(err, "conflict") {
		return nil, fmt.Errorf("%w (%v)", ErrRemoteChanged, err)
	}
	if err != nil {
		return nil, err
	}
	out := s.decrypt(*updated)
	if out.ID != n.ID || out.Err != nil {
		return nil, errors.New("the server returned a different item than requested")
	}
	return out, nil
}
