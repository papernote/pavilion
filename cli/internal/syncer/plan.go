package syncer

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"pavilion/cli/internal/crypto"
)

// maxCompare limits downloads that only serve to avoid uploading a file with a new date but equal content.
const maxCompare = 16 << 20

type actionKind int

const (
	mkdirLocal actionKind = iota
	mkdirRemote
	renameLocal
	renameRemote
	uploadNew
	uploadChange
	downloadNew
	downloadChange
	compare
	verify
	trashLocal
	trashRemote
	rmdirLocal
	trashRemoteFolder
	adopt
	forget
)

type action struct {
	kind   actionKind
	path   string
	to     string
	local  *localItem
	remote *remoteItem
	birth  int64
	// subtree is what a remote folder contained when its deletion was planned.
	subtree map[crypto.ID]*remoteItem
}

func (a action) String() string {
	switch a.kind {
	case mkdirLocal:
		return "create local folder " + a.path
	case mkdirRemote:
		return "create remote folder " + a.path
	case renameLocal:
		return "rename local " + a.path + " to " + a.to
	case renameRemote:
		return "rename remote " + a.path + " to " + a.to
	case uploadNew:
		return "upload " + a.path
	case uploadChange:
		return "upload changed " + a.path
	case downloadNew:
		return "download " + a.path
	case downloadChange:
		return "download changed " + a.path
	case compare:
		return "compare, and keep both if different: " + a.path
	case verify:
		return "compare, and upload if different: " + a.path
	case trashLocal:
		return "move local file to trash " + a.path
	case trashRemote:
		return "move remote file to trash " + a.path
	case rmdirLocal:
		return "remove local folder " + a.path
	case trashRemoteFolder:
		return "move remote folder to trash " + a.path
	}
	return a.path
}

func (a action) silent() bool { return a.kind == adopt || a.kind == forget }

type plan struct {
	actions []action
	notices []string
	// localDeletes and remoteDeletes hold files and folders for the mass deletion guard.
	localDeletes, remoteDeletes []string
	// missing lists known paths that are gone locally but still exist remotely.
	missing []string
}

type planner struct {
	base   map[string]Entry
	local  map[string]*localItem
	remote map[string]*remoteItem
	frozen map[string]bool
	// alive holds every path that exists on some side after the sync, with its ancestors.
	alive map[string]bool
	// notRenames lists paths whose inode was reused for a different file.
	notRenames map[string]bool
	out        plan
}

func buildPlan(base map[string]Entry, local *localView, rem *remoteView, notRenames map[string]bool) plan {
	p := &planner{
		base: maps.Clone(base), local: maps.Clone(local.items), remote: maps.Clone(rem.items),
		frozen: map[string]bool{}, alive: map[string]bool{}, notRenames: notRenames,
	}
	p.freeze(local, rem)
	p.planRemoteRenames()
	p.planLocalRenames()
	p.findMissing()

	paths := map[string]bool{}
	for q := range p.base {
		paths[q] = true
	}
	for q := range p.local {
		paths[q] = true
	}
	for q := range p.remote {
		paths[q] = true
	}
	sorted := slices.Sorted(maps.Keys(paths))
	var folders []string
	var deletes []action
	for _, q := range sorted {
		if p.isFrozen(q) {
			p.markAlive(q)
			continue
		}
		l, r := p.local[q], p.remote[q]
		b, known := p.base[q]
		if (l != nil && l.Dir) || (r != nil && r.Dir) || (l == nil && r == nil && known && b.Dir) {
			folders = append(folders, q)
			continue
		}
		kind, act := decideFile(b, known && !b.Dir, l, r)
		if !act {
			p.markAlive(q)
			continue
		}
		a := action{kind: kind, path: q, local: l, remote: r}
		if kind == trashLocal || kind == trashRemote {
			deletes = append(deletes, a)
			continue
		}
		if kind != forget {
			p.markAlive(q)
		}
		p.out.actions = append(p.out.actions, a)
	}
	p.planFolders(folders, deletes)
	return p.out
}

// decideFile compares both sides with the previous sync; act is false when nothing changed.
func decideFile(b Entry, known bool, l *localItem, r *remoteItem) (kind actionKind, act bool) {
	localSame, remoteSame := known && l != nil && l.alike(b), known && r != nil && r.same(b)
	switch {
	case l == nil && r == nil:
		return forget, true
	case l != nil && r != nil:
		switch {
		case localSame && remoteSame:
			return verify, !l.same(b)
		case remoteSame && l.Size == b.Size && l.Size <= maxCompare:
			return verify, true
		case remoteSame:
			return uploadChange, true
		case localSame:
			return downloadChange, true
		}
		return compare, true
	case l != nil:
		if localSame {
			return trashLocal, true
		}
		return uploadNew, true
	}
	if remoteSame {
		return trashRemote, true
	}
	return downloadNew, true
}

func (p *planner) freeze(local *localView, rem *remoteView) {
	p.out.notices = append(p.out.notices, rem.notices...)
	for _, q := range slices.Sorted(maps.Keys(local.blocked)) {
		p.frozen[q] = true
		p.out.notices = append(p.out.notices, fmt.Sprintf("local %s %s", q, local.blocked[q]))
	}
	for _, q := range slices.Sorted(maps.Keys(rem.blocked)) {
		p.frozen[q] = true
		p.out.notices = append(p.out.notices, fmt.Sprintf("remote /%s %s", q, rem.blocked[q]))
	}
	for q, e := range p.base {
		if rem.blockedIDs[e.NodeID] {
			p.frozen[q] = true
		}
	}
	for q, l := range p.local {
		if r := p.remote[q]; r != nil && r.Dir != l.Dir {
			p.frozen[q] = true
			p.out.notices = append(p.out.notices, q+" is a file on one side and a folder on the other; rename one of them")
		}
	}
	for q := range p.frozen {
		p.markAlive(q)
	}
	for _, q := range rem.keep {
		p.markAlive(q)
	}
}

func (p *planner) isFrozen(q string) bool {
	for ; q != "."; q = path.Dir(q) {
		if p.frozen[q] {
			return true
		}
	}
	return false
}

func (p *planner) markAlive(q string) {
	for ; q != "." && q != "" && !p.alive[q]; q = path.Dir(q) {
		p.alive[q] = true
	}
}

func (p *planner) isFree(q string) bool {
	_, known := p.base[q]
	return !known && p.local[q] == nil && p.remote[q] == nil && !p.isFrozen(q)
}

// parentsAreFolders is false when a file on either side occupies a parent path.
func (p *planner) parentsAreFolders(q string) bool {
	for q = path.Dir(q); q != "."; q = path.Dir(q) {
		if l := p.local[q]; l != nil && !l.Dir {
			return false
		}
		if r := p.remote[q]; r != nil && !r.Dir {
			return false
		}
	}
	return true
}

func (p *planner) findMissing() {
	exists := map[crypto.ID]bool{}
	for _, r := range p.remote {
		exists[r.Node.ID] = true
	}
	for _, q := range slices.Sorted(maps.Keys(p.base)) {
		if p.local[q] == nil && exists[p.base[q].NodeID] && !p.isFrozen(q) {
			p.out.missing = append(p.out.missing, q)
		}
	}
}

func (p *planner) planRemoteRenames() {
	byID := map[crypto.ID]string{}
	for q, r := range p.remote {
		byID[r.Node.ID] = q
	}
	for _, from := range slices.Sorted(maps.Keys(p.base)) {
		b := p.base[from]
		to, exists := byID[b.NodeID]
		l := p.local[from]
		if b.Dir || !exists || to == from || p.remote[from] != nil || l == nil || !l.alike(b) || p.isFrozen(from) {
			continue
		}
		r := p.remote[to]
		delete(p.remote, to)
		free := p.isFree(to) && !r.Dir && p.parentsAreFolders(to)
		p.remote[to] = r
		if !free {
			continue
		}
		p.out.actions = append(p.out.actions, action{kind: renameLocal, path: from, to: to, local: l, remote: r})
		p.local[to], p.base[to] = l, b
		delete(p.local, from)
		delete(p.base, from)
	}
}

func (p *planner) planLocalRenames() {
	byInode := map[uint64][]string{}
	for q, l := range p.local {
		if !l.Dir && l.Inode != 0 {
			byInode[l.Inode] = append(byInode[l.Inode], q)
		}
	}
	for _, from := range slices.Sorted(maps.Keys(p.base)) {
		b := p.base[from]
		r := p.remote[from]
		if b.Dir || p.local[from] != nil || r == nil || r.Dir || r.Node.ID != b.NodeID || p.isFrozen(from) || len(byInode[b.Inode]) != 1 {
			continue
		}
		to := byInode[b.Inode][0]
		l := p.local[to]
		delete(p.local, to)
		free := p.isFree(to) && !p.notRenames[to] && l.alike(b) && p.parentsAreFolders(to)
		p.local[to] = l
		if !free {
			continue
		}
		p.out.actions = append(p.out.actions, action{kind: renameRemote, path: from, to: to, local: l, remote: r, birth: b.Birth})
		// Renaming a file sets its change time.
		b.Changed = l.Changed
		p.remote[to], p.base[to] = r, b
		delete(p.remote, from)
		delete(p.base, from)
	}
}

// planFolders decides folders deepest first, because a folder may only go when nothing below it stays.
func (p *planner) planFolders(folders []string, deletes []action) {
	var create []action
	var gone []string
	for _, q := range slices.Backward(folders) {
		l, r := p.local[q], p.remote[q]
		b, known := p.base[q]
		known = known && b.Dir
		a := action{path: q, local: l, remote: r}
		switch {
		case l != nil && r != nil:
			p.markAlive(q)
			if !known || r.Node.ID != b.NodeID {
				a.kind = adopt
				create = append(create, a)
			}
		case l == nil && r == nil:
			a.kind = forget
			create = append(create, a)
		case known && !p.alive[q]:
			gone = append(gone, q)
		default:
			p.markAlive(q)
			a.kind = mkdirLocal
			if l != nil {
				a.kind = mkdirRemote
			}
			create = append(create, a)
		}
	}
	slices.Reverse(create)
	p.out.actions = append(create, p.out.actions...)

	remoteGone := map[string]bool{}
	for _, q := range gone {
		if p.remote[q] != nil {
			remoteGone[q] = true
		}
	}
	for _, a := range deletes {
		if a.kind == trashLocal {
			p.out.localDeletes = append(p.out.localDeletes, a.path)
			p.out.actions = append(p.out.actions, a)
			continue
		}
		p.out.remoteDeletes = append(p.out.remoteDeletes, a.path)
		if !remoteGone[path.Dir(a.path)] {
			p.out.actions = append(p.out.actions, a)
		}
	}
	for _, q := range gone {
		if !remoteGone[q] {
			p.out.localDeletes = append(p.out.localDeletes, q)
			p.out.actions = append(p.out.actions, action{kind: rmdirLocal, path: q, local: p.local[q]})
			continue
		}
		p.out.remoteDeletes = append(p.out.remoteDeletes, q)
		if !remoteGone[path.Dir(q)] {
			p.out.actions = append(p.out.actions, action{kind: trashRemoteFolder, path: q, remote: p.remote[q], subtree: p.subtree(q)})
		}
	}
}

func (p *planner) subtree(top string) map[crypto.ID]*remoteItem {
	out := map[crypto.ID]*remoteItem{}
	for q, r := range p.remote {
		if strings.HasPrefix(q, top+"/") {
			out[r.Node.ID] = r
		}
	}
	return out
}
