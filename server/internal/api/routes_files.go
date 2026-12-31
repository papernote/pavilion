package api

import (
	"time"

	"pavilion/server/internal/auth"
	"pavilion/server/internal/files"
	"pavilion/server/internal/folders"
	"pavilion/server/internal/identity"
	"pavilion/server/internal/sharing"
	"pavilion/server/internal/uploads"
)

const (
	chunkTransferLimit = 15 * time.Minute
	// diskWorkLimit suits commits that copy to another file system and deletions of very many files.
	diskWorkLimit = time.Hour
)

func registerFiles(rt *Router, d *Deps) {
	nodes := nodeHandlers{files.NewService(d.DB, d.Store, d.Log), folders.NewService(d.DB, d.Store, d.Log), d}
	up := uploadHandlers{uploads.NewService(d.DB, d.Store, d.Settings, d.Log)}
	shares := shareHandlers{sharing.NewService(d.DB, d.Store, d.Settings, d.Log), d.Settings, d, auth.NewLimiter()}
	slow, diskWork := AllowSlowTransfer(chunkTransferLimit), AllowSlowTransfer(diskWorkLimit)
	lookups, sharing, changes := LimitLookups(), LimitSharing(), limitNodeChanges()

	for _, g := range []*Group{rt.Internal.With(RequireDevice), rt.External.With(RequireDevice)} {
		read := g.With(RequireScope(identity.FilesRead))
		read.Handle("GET", "/nodes", domain(nodes.list))
		read.Handle("GET", "/nodes/{id}", domain(nodes.get))
		read.Handle("GET", "/nodes/sizes", domain(nodes.sizes))
		read.With(slow).Handle("GET", "/nodes/{id}/content/{contentId}/chunks/{index}", domain(nodes.chunk))

		g.With(RequireScope(identity.FoldersWrite), changes).Handle("POST", "/nodes", domain(nodes.create))
		// These two check the scope themselves, because it depends on the kind of node.
		g.With(changes).Handle("PATCH", "/nodes/{id}", domain(nodes.update))
		g.With(changes).Handle("POST", "/nodes/{id}/copy", domain(nodes.copy))

		remove := g.With(RequireScope(identity.FilesDelete), changes)
		remove.Handle("POST", "/nodes/{id}/trash", domain(nodes.trash))
		remove.Handle("POST", "/nodes/{id}/restore", domain(nodes.restore))
		remove.With(diskWork).Handle("DELETE", "/nodes/{id}", domain(nodes.remove))

		write := g.With(RequireScope(identity.FilesWrite))
		write.With(changes).Handle("POST", "/uploads", domain(up.create))
		write.Handle("GET", "/uploads", domain(up.list))
		write.Handle("GET", "/uploads/{id}", domain(up.get))
		write.With(slow).Handle("PUT", "/uploads/{id}/chunks/{index}", domain(up.putChunk))
		write.With(changes, diskWork).Handle("POST", "/uploads/{id}/commit", domain(up.commit))
		write.Handle("DELETE", "/uploads/{id}", domain(up.abort))

		shared := g.With(RequireScope(identity.SharesRead))
		shared.Handle("GET", "/shares", domain(shares.list))
		shared.Handle("GET", "/shares/incoming", domain(shares.incoming))
		shared.With(slow).Handle("GET", "/shares/{id}/nodes/{nodeId}/chunks/{index}", domain(shares.chunk))
		shared.Handle("GET", "/shares/{id}", domain(shares.items))

		share := g.With(RequireScope(identity.SharesWrite))
		share.With(sharing).Handle("POST", "/shares", domain(shares.create))
		share.Handle("DELETE", "/shares/{id}", domain(shares.remove))
		share.With(lookups).Handle("GET", "/users/lookup", domain(shares.lookup))
	}

	rt.Internal.With(RequireDevice, diskWork).Handle("POST", "/trash/empty", domain(nodes.emptyTrash))
	rt.Internal.With(RequireDevice).Handle("GET", "/trash/cleanup", domain(nodes.countExpired))
	rt.Internal.With(RequireDevice, changes).Handle("POST", "/trash/cleanup", domain(nodes.setTrashDays))
	rt.Internal.With(RequireDevice, changes, diskWork).Handle("POST", "/nodes/delete-exact", domain(nodes.removeExact))
	updating := rt.Internal.With(RequireDevice)
	updating.Handle("GET", "/shares/incomplete", domain(shares.incomplete))
	updating.With(changes).Handle("POST", "/shares/{id}/items", domain(shares.addItems))
	updating.With(changes).Handle("DELETE", "/shares/{id}/updates", domain(shares.stopUpdates))
	public := rt.Internal.With(limitPublic())
	public.Handle("GET", "/public/shares/{id}", domain(shares.public))
	public.Handle("POST", "/public/shares/{id}/unlock", domain(shares.unlock))
	public.With(slow).Handle("GET", "/public/shares/{id}/nodes/{nodeId}/chunks/{index}", domain(shares.publicChunk))
}
