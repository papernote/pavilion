package syncer

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"pavilion/cli/internal/crypto"
	"pavilion/cli/internal/localfs"
	"pavilion/cli/internal/remote"
	"pavilion/cli/internal/term"
)

type localItem struct {
	Dir      bool
	Size     int64
	Modified int64
	// Changed is the inode change time, which a program cannot set back.
	Changed int64
	Inode   uint64
}

func (l *localItem) same(e Entry) bool {
	return l.alike(e) && (l.Inode == e.Inode || l.Inode == 0 || e.Inode == 0) &&
		(l.Changed == e.Changed || l.Changed == 0 || e.Changed == 0)
}

// alike ignores the inode and its change time, which also differ after copying a folder or changing permissions.
func (l *localItem) alike(e Entry) bool {
	return l.Dir == e.Dir && (l.Dir || (l.Size == e.Size && l.Modified == e.Modified))
}

func newLocalItem(info fs.FileInfo) *localItem {
	if info.IsDir() {
		return &localItem{Dir: true}
	}
	return &localItem{Size: info.Size(), Modified: info.ModTime().UnixNano(), Changed: localfs.ChangeTime(info), Inode: localfs.Inode(info)}
}

type localView struct {
	items map[string]*localItem
	// blocked paths exist but cannot be synchronized, so nothing at or below them may be touched.
	blocked map[string]string
	private func(fs.FileInfo) bool
	// leftovers are temporary files that an earlier run with the same owner could not remove.
	leftovers []string
	owner     crypto.ID
}

// scanLocal blocks folders for which private returns true.
func scanLocal(root *os.Root, private func(fs.FileInfo) bool, owner crypto.ID) (*localView, error) {
	v := &localView{items: map[string]*localItem{}, blocked: map[string]string{}, private: private, owner: owner}
	top, err := readDir(root, ".")
	if err != nil {
		return nil, err
	}
	v.scan(root, "", top)
	return v, nil
}

func readDir(root *os.Root, dir string) ([]os.DirEntry, error) {
	f, err := root.Open(filepath.FromSlash(dir))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

func (v *localView) scan(root *os.Root, dir string, entries []os.DirEntry) {
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), localfs.ReservedPrefix) {
			if e.Type().IsRegular() && localfs.IsTempOf(v.owner, e.Name()) {
				v.leftovers = append(v.leftovers, path.Join(dir, e.Name()))
			}
			continue
		}
		p := path.Join(dir, e.Name())
		info, err := root.Lstat(filepath.FromSlash(p))
		if err != nil {
			v.blocked[p] = "cannot be read: " + err.Error()
			continue
		}
		if reason := unsyncable(e.Name(), info); reason != "" {
			v.blocked[p] = reason
			continue
		}
		if !info.IsDir() {
			v.items[p] = newLocalItem(info)
			continue
		}
		if v.private(info) {
			v.blocked[p] = "holds the pavilion configuration"
			continue
		}
		children, err := readDir(root, p)
		if err != nil {
			v.blocked[p] = "cannot be read: " + err.Error()
			continue
		}
		v.items[p] = newLocalItem(info)
		v.scan(root, p, children)
	}
}

func unsyncable(name string, info fs.FileInfo) string {
	if info.Mode()&fs.ModeSymlink != 0 {
		return "is a symbolic link"
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return "is not a regular file"
	}
	if err := localfs.CheckName(name); err != nil {
		return err.Error()
	}
	if err := remote.CheckNewName(name); err != nil {
		return err.Error()
	}
	return ""
}

type remoteItem struct {
	Dir  bool
	Node *remote.Node
}

func (r *remoteItem) same(e Entry) bool {
	if r.Dir != e.Dir || r.Node.ID != e.NodeID {
		return false
	}
	return r.Dir || (e.ContentID != nil && r.Node.Content.ID == *e.ContentID)
}

type remoteView struct {
	items   map[string]*remoteItem
	blocked map[string]string
	// blockedIDs are items without a usable path; keep lists the folders that contain them.
	blockedIDs map[crypto.ID]bool
	keep       []string
	skip       map[crypto.ID]bool
	notices    []string
}

func scanRemote(tree *remote.Tree, top *remote.Node, foldCase bool, skip map[crypto.ID]bool) *remoteView {
	v := &remoteView{skip: skip, items: map[string]*remoteItem{}, blocked: map[string]string{}, blockedIDs: map[crypto.ID]bool{}}
	v.scan(tree, top, "", foldCase)
	return v
}

func (v *remoteView) scan(tree *remote.Tree, folder *remote.Node, dir string, foldCase bool) {
	key := func(name string) string {
		if foldCase {
			return localfs.Fold(name)
		}
		return name
	}
	children := slices.DeleteFunc(slices.Clone(tree.Below(folder)), func(n *remote.Node) bool { return v.skip[n.ID] })
	count := map[string]int{}
	for _, n := range children {
		if n.Err == nil {
			count[key(n.Meta.Name)]++
		}
	}
	for _, n := range children {
		reason := ""
		switch {
		case n.Err != nil:
			reason = "cannot be decrypted: " + n.Err.Error()
		case localfs.CheckName(n.Meta.Name) != nil:
			reason = localfs.CheckName(n.Meta.Name).Error()
		case strings.HasPrefix(n.Meta.Name, localfs.ReservedPrefix):
			reason = "has a name reserved for pavilion"
		}
		if reason != "" {
			v.keep = append(v.keep, dir)
			v.blockIDs(tree, n)
			v.notices = append(v.notices, fmt.Sprintf("remote %s (id:%s) %s", term.Clean(path.Join("/", dir, n.Name())), n.ID, reason))
			continue
		}
		p := path.Join(dir, n.Meta.Name)
		if count[key(n.Meta.Name)] > 1 {
			v.blocked[p] = "shares its name with another remote item; rename one of them (id:" + n.ID.String() + ")"
			v.blockIDs(tree, n)
			continue
		}
		v.items[p] = &remoteItem{Dir: n.IsDir(), Node: n}
		if n.IsDir() {
			v.scan(tree, n, p, foldCase)
		}
	}
}

func (v *remoteView) blockIDs(tree *remote.Tree, n *remote.Node) {
	v.blockedIDs[n.ID] = true
	for _, child := range tree.Below(n) {
		v.blockIDs(tree, child)
	}
}
