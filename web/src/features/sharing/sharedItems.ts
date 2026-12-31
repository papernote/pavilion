import { type Archive, createArchive } from '@/features/downloads/archive'
import type { FileItem } from '@/features/files/item'
import { toDisplayName } from '@/features/files/names'
import type { TreeNode } from '@/features/files/operations'
import type { RemoteFile } from '@/features/files/remoteFile'
import { sortItems } from '@/features/files/sort'
import { t } from '@/i18n'
import { api } from '@/services/api/client'
import type { SharedItem, Timestamp } from '@/services/api/types'
import {
  fromBase64Url,
  openContentKey,
  openMetadata,
  openSharedNodeKey,
  type ShareKey,
  UnsupportedAlgorithmError,
  UnsupportedVersionError,
} from '@/services/crypto'

export interface SharedEntry {
  item: FileItem
  /** Null for folders and unreadable items. */
  file: RemoteFile | null
}

interface SharedSource {
  shareId: string
  createdAt: Timestamp
  /** API path of the share, below which its chunks are served. */
  path: string
  /** Adds what a link with a password needs with every request. */
  authorize?: Authorize
}

export type Authorize = <T>(request: (headers: Record<string, string>) => Promise<T>) => Promise<T>

export const withoutAccess: Authorize = (request) => request({})

export const isUnsupported = (error: unknown) =>
  error instanceof UnsupportedVersionError || error instanceof UnsupportedAlgorithmError

async function openSharedItem(shareKey: ShareKey, shared: SharedItem, source: SharedSource): Promise<SharedEntry> {
  const { node_id: id, parent_id: parentId, kind, content, meta_envelope: metaEnvelope } = shared
  const { shareId, createdAt, path, authorize = withoutAccess } = source
  // Record overhead: a 12 byte nonce and a 16 byte tag.
  const size = content && Math.max(0, content.encrypted_size - content.chunk_count * 28)
  const base = {
    id,
    kind,
    parentId,
    size,
    node: {
      id,
      parent_id: parentId,
      kind,
      key_envelope: '',
      meta_envelope: metaEnvelope,
      content,
      starred: false,
      revision: 0,
      created_at: createdAt,
      updated_at: createdAt,
      trashed_at: null,
    },
  }
  try {
    const key = await openSharedNodeKey(shareKey, fromBase64Url(shared.key_envelope), shareId, id)
    const meta = await openMetadata(key, fromBase64Url(metaEnvelope), id)
    const item: FileItem = { ...base, readable: true, key, meta, label: toDisplayName(meta.name), modified: meta.modified ?? createdAt }
    if (kind !== 'file' || !content) return { item, file: null }
    const file: RemoteFile = {
      name: meta.name,
      mime: meta.mime,
      size: size ?? 0,
      content: {
        contentId: content.id,
        manifestEnvelope: fromBase64Url(content.manifest_envelope),
        chunkSize: content.chunk_size,
        chunkCount: content.chunk_count,
      },
      openKey: () => openContentKey(key, fromBase64Url(content.key_envelope), id, content.id),
      fetchChunk: (index, signal) =>
        authorize((headers) => api.getBytes(`${path}/nodes/${id}/chunks/${index}`, { signal, headers, query: { content: content.id } })),
    }
    return { item, file }
  } catch (error) {
    const item: FileItem = {
      ...base,
      readable: false,
      problem: isUnsupported(error) ? 'unsupported' : 'damaged',
      label: kind === 'folder' ? t('files.unreadableFolder') : t('files.unreadableFile'),
      modified: createdAt,
    }
    return { item, file: null }
  }
}

/** Opens items of someone else: the server sets the folder structure, not the names or contents. */
export function openSharedItems(shareKey: ShareKey, items: readonly SharedItem[], source: SharedSource): Promise<SharedEntry[]> {
  // With unique IDs every item has one parent, so nothing below the top level can form a cycle.
  const unique = new Map(items.map((item) => [item.node_id, item]))
  return Promise.all(Array.from(unique.values(), (item) => openSharedItem(shareKey, item, source)))
}

export function childrenOf(entries: readonly SharedEntry[], parentId: string | null): SharedEntry[] {
  const inside = new Map(entries.filter(({ item }) => item.parentId === parentId).map((entry) => [entry.item.id, entry]))
  const sorted = sortItems(Array.from(inside.values(), ({ item }) => item), { key: 'name', direction: 'asc' })
  return sorted.flatMap(({ id }) => inside.get(id) ?? [])
}

/** Packs the given entries with everything below them. */
export function sharedArchive(entries: readonly SharedEntry[], roots: readonly SharedEntry[]): Archive {
  const byParent = new Map<string | null, SharedEntry[]>()
  for (const entry of entries) {
    const siblings = byParent.get(entry.item.parentId)
    if (siblings) siblings.push(entry)
    else byParent.set(entry.item.parentId, [entry])
  }
  const toTree = ({ item, file }: SharedEntry): TreeNode => ({ item, file, children: (byParent.get(item.id) ?? []).map(toTree) })
  return createArchive(roots.map(toTree)).archive
}

export function describeNames(labels: readonly string[]): string {
  const [first = t('sharing.itemsUnnamed'), ...others] = labels
  return others.length === 0 ? first : t('sharing.namesAndMore', { name: first, count: others.length })
}
