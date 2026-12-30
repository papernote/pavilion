import type { FileItem, ReadableItem } from '@/features/files/item'
import { nodeStore } from '@/features/files/nodeStore'
import { loadTree, type TreeNode, withoutNested } from '@/features/files/operations'
import { remoteFile } from '@/features/files/remoteFile'
import { api } from '@/services/api/client'
import type { DeleteExactRequest } from '@/services/api/types'
import { newId } from '@/services/crypto'
import { withRetry } from '@/utils/retry'
import { addEntries, type SafeEntry } from './safeIndex'
import { safeSessions } from './safeSession'
import { safeUploads } from './safeUploads'

const DELETE_BATCH = 500
const DELETE_TIMEOUT = 15 * 60_000

type Original = DeleteExactRequest['nodes'][number]

const originalOf = ({ id, node }: FileItem): Original => ({ id, revision: node.revision })

/** Deletes only what has not changed since it was read, and folders only when nothing is left in them. */
async function deleteOriginals(originals: readonly Original[]): Promise<Original[]> {
  const deleted = new Set<string>()
  for (let start = 0; start < originals.length; start += DELETE_BATCH) {
    const body: DeleteExactRequest = { nodes: originals.slice(start, start + DELETE_BATCH) }
    const send = () => api.post<{ deleted: string[] }>('/nodes/delete-exact', body, { timeout: DELETE_TIMEOUT })
    for (const id of (await withRetry(send)).deleted) deleted.add(id)
  }
  nodeStore.remove(Array.from(deleted))
  return originals.filter(({ id }) => !deleted.has(id))
}

/**
 * Copies files and folders into an open vault and deletes the originals once the vault holds them.
 * The callback learns how many stayed; it runs again when a failed file is repeated.
 */
export async function moveToSafe(
  items: readonly FileItem[],
  safeId: string,
  folderId: string | null,
  onSettled: (kept: number) => void,
): Promise<void> {
  const release = safeSessions.hold(safeId)
  try {
    const trees = await Promise.all((await withoutNested(items)).map((item) => loadTree(item)))
    const folders: SafeEntry[] = []
    const files: { item: ReadableItem; parentId: string | null }[] = []
    let originalFolders: Original[] = []
    let unreadable = 0
    const visit = ({ item, children }: TreeNode, parentId: string | null) => {
      if (!item.readable) {
        unreadable++
        return
      }
      if (item.kind === 'file') {
        files.push({ item, parentId })
        return
      }
      const id = newId()
      const { name, description } = item.meta
      folders.push({ id, parentId, name, modified: item.modified, added: item.node.created_at, ...(description && { description }), file: null })
      children.forEach((child) => visit(child, id))
      // After its children, because the server deletes in this order.
      originalFolders.push(originalOf(item))
    }
    trees.forEach((tree) => visit(tree, folderId))
    if (folders.length > 0) await safeSessions.change(safeId, addEntries(folders))

    const stored: Original[] = []
    // Failed and cancelled files count as well, because their originals are still there.
    let keptFiles = files.length
    // One after another, so that folders are tried only after the files in them.
    let deletion = Promise.resolve()
    const settle = () => {
      deletion = deletion.then(async () => {
        const batch = stored.splice(0)
        try {
          keptFiles -= batch.length - (await deleteOriginals(batch)).length
          originalFolders = await deleteOriginals(originalFolders)
        } catch {
          // Repeating the deletion is harmless, because the server skips what is gone.
          stored.push(...batch)
        }
        onSettled(unreadable + keptFiles + originalFolders.length)
        nodeStore.invalidate()
      })
    }
    safeUploads.add(
      safeId,
      files.flatMap(({ item, parentId }) => {
        const file = remoteFile(item)
        if (!file) return []
        const { name, mime, description } = item.meta
        return {
          source: { type: 'remote' as const, file },
          name,
          size: file.size,
          mime,
          description,
          modified: item.modified,
          added: item.node.created_at,
          path: [],
          parentId,
          onStored: () => void stored.push(originalOf(item)),
        }
      }),
      settle,
    )
    if (files.length === 0) settle()
  } finally {
    release()
  }
}
