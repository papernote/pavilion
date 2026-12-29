// Package identity carries the authenticated caller through a request context.
package identity

import (
	"context"
	"slices"
)

type Scope string

const (
	FilesRead    Scope = "files:read"
	FilesWrite   Scope = "files:write"
	FilesDelete  Scope = "files:delete"
	FoldersWrite Scope = "folders:write"
	SharesRead   Scope = "shares:read"
	SharesWrite  Scope = "shares:write"
)

var AllScopes = []Scope{FilesRead, FilesWrite, FilesDelete, FoldersWrite, SharesRead, SharesWrite}

// Principal is a caller authenticated by a session or an API token, never both.
type Principal struct {
	UserID    string
	Username  string
	Admin     bool
	DeviceID  string // empty until the browser or token registers a device
	SessionID string
	TokenID   string
	Scopes    []Scope
}

// Can reports whether the caller holds the scope; sessions are not limited by scopes.
func (p Principal) Can(s Scope) bool {
	if p.TokenID == "" {
		return p.SessionID != ""
	}
	return slices.Contains(p.Scopes, s)
}

type key struct{}

func With(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, key{}, p)
}

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(key{}).(Principal)
	return p, ok
}
