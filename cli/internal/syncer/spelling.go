package syncer

import (
	"maps"
	"path"
	"slices"

	"pavilion/cli/internal/localfs"
)

// adoptSpelling renames local and known paths to the remote spelling where the filesystem treats both as equal.
func adoptSpelling(base map[string]Entry, local *localView, rem *remoteView) {
	byFold := map[string]string{}
	for p := range rem.items {
		byFold[localfs.Fold(p)] = p
	}
	// Any spelling of a blocked item keeps the local one from looking new.
	for _, p := range slices.Sorted(maps.Keys(rem.blocked)) {
		if _, known := byFold[localfs.Fold(p)]; !known {
			byFold[localfs.Fold(p)] = p
		}
	}
	respell(base, byFold)
	respell(local.items, byFold)
	respell(local.blocked, byFold)
}

func respell[T any](items map[string]T, byFold map[string]string) {
	var canonical func(string) string
	canonical = func(p string) string {
		if p == "." {
			return p
		}
		if known, ok := byFold[localfs.Fold(p)]; ok {
			return known
		}
		return path.Join(canonical(path.Dir(p)), path.Base(p))
	}
	count := map[string]int{}
	for p := range items {
		count[localfs.Fold(p)]++
	}
	changed := map[string]T{}
	for p, item := range items {
		if to := canonical(p); to != p && count[localfs.Fold(p)] == 1 {
			changed[to] = item
			delete(items, p)
		}
	}
	for p, item := range changed {
		items[p] = item
	}
}
