import type { FileItem } from '@/features/files/item'
import { toDisplayName } from '@/features/files/names'
import type { TreeNode } from '@/features/files/operations'
import { provideFile, remoteFile, type RemoteFile } from '@/features/files/remoteFile'
import { api } from '@/services/api/client'
import { assertKeyLength, type NodeMetadata, safeBlockId, safeLayout } from '@/services/crypto'
import { t } from '@/i18n'
import { childrenOf, groupByParent, pathTo, type SafeEntry, type SafeFile, type SafeTree } from './safeIndex'
import type { SafeSummary } from './safeSession'

/** Entries have no node key, and nothing that needs one is offered for them. */
const noKey = assertKeyLength(new Uint8Array(32))

const items = new WeakMap<SafeEntry, FileItem>()

function toRemoteFile(safeId: string, { id, name }: SafeEntry, { size, mime, key, root }: SafeFile): RemoteFile {
  return {
    name,
    mime,
    size,
    content: { ...safeLayout(id, size), root },
    openKey: () => Promise.resolve(key),
    fetchChunk: async (index, signal) => api.getBytes(`/safes/${safeId}/blocks/${await safeBlockId(key, index)}`, { signal }),
    isPadded: true,
    safeId,
  }
}

/** Presents an entry like any other file, so that lists, previews and downloads work with it. */
export function toItem(safeId: string, entry: SafeEntry): FileItem {
  const known = items.get(entry)
  if (known) return known
  const { id, parentId, name, modified, added, description, file } = entry
  const meta: NodeMetadata = {
    name,
    modified,
    ...(description !== undefined && { description }),
    ...(file && { size: file.size }),
    ...(file?.mime !== undefined && { mime: file.mime }),
  }
  const kind = file ? 'file' : 'folder'
  const content = file && { id, encrypted_size: 0, chunk_size: 0, chunk_count: 0, key_envelope: '', manifest_envelope: '' }
  const item: FileItem = {
    id,
    kind,
    parentId,
    node: {
      id,
      parent_id: parentId,
      kind,
      key_envelope: '',
      meta_envelope: '',
      content,
      starred: false,
      revision: 0,
      created_at: added,
      updated_at: modified,
      trashed_at: null,
    },
    label: toDisplayName(name),
    size: file?.size ?? null,
    modified,
    readable: true,
    key: noKey,
    meta,
  }
  if (file) provideFile(meta, toRemoteFile(safeId, entry, file))
  items.set(entry, item)
  return item
}

/** Presents a vault in My Files like a folder; the server knows neither its size nor a date. */
export function toVaultItem({ id, name }: SafeSummary, isOpen: boolean): FileItem {
  const base = {
    id,
    kind: 'folder' as const,
    parentId: null,
    node: {
      id,
      parent_id: null,
      kind: 'folder' as const,
      key_envelope: '',
      meta_envelope: '',
      content: null,
      starred: false,
      revision: 0,
      created_at: 0,
      updated_at: 0,
      trashed_at: null,
    },
    size: null,
    modified: 0,
    safe: { isOpen },
  }
  if (name === null) return { ...base, readable: false, problem: 'damaged', get label() { return t('safes.unreadable') } }
  return { ...base, readable: true, label: toDisplayName(name), key: noKey, meta: { name } }
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })
const toCrumb = ({ id, name }: SafeEntry) => ({ id, label: toDisplayName(name) })

/** The path to a folder and the folders in it, for dialogs that ask for a target. */
export const folderChoices = (tree: SafeTree, folderId: string | null) => ({
  path: pathTo(tree, folderId).map(toCrumb),
  folders: childrenOf(tree, folderId)
    .filter(({ file }) => !file)
    .map(toCrumb)
    .sort((a, b) => collator.compare(a.label, b.label)),
})

/** The entries with everything below them, for downloads. */
export function toTrees(safeId: string, tree: SafeTree, ids: readonly string[]): TreeNode[] {
  const byParent = groupByParent(tree)
  const build = (entry: SafeEntry): TreeNode => {
    const item = toItem(safeId, entry)
    return { item, file: item.readable ? remoteFile(item) : null, children: (byParent.get(entry.id) ?? []).map(build) }
  }
  return ids.flatMap((id) => tree.get(id) ?? []).map(build)
}
