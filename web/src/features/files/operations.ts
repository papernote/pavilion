import { t } from '@/i18n'
import { api, ApiError } from '@/services/api/client'
import type { CopyNodeRequest, CreateFolderRequest, Node, PatchNodeRequest } from '@/services/api/types'
import {
  fromBase64Url,
  generateNodeKey,
  newId,
  openContentKey,
  sealContentKey,
  sealMetadata,
  sealNodeKey,
  toBase64Url,
  type NodeMetadata,
} from '@/services/crypto'
import { getVault } from '@/services/vault/session'
import { forEachLimit, Semaphore } from '@/utils/pool'
import { withRetry } from '@/utils/retry'
import { UserError } from './errors'
import type { FileItem, ReadableItem } from './item'
import { nameKey, nameProblem, uniqueName } from './names'
import { nodeStore } from './nodeStore'
import type { RemoteFile } from './remoteFile'

const PARALLEL = 4
const ATTEMPTS = 3
/** The server answers only after it has deleted everything. */
const DELETE_TIMEOUT = 15 * 60_000

const isConflict = (error: unknown) => error instanceof ApiError && error.code === 'conflict'
export const isMissing = (error: unknown) => error instanceof ApiError && error.code === 'not_found'
const retry = <T>(work: () => Promise<T>) => withRetry(work, { attempts: ATTEMPTS })

const nameKeys = (items: readonly FileItem[], exceptId?: string) =>
  new Set(items.flatMap((item) => (item.readable && item.id !== exceptId ? [nameKey(item.meta.name)] : [])))

async function takenNames(parentId: string | null, exceptId?: string): Promise<Set<string>> {
  return nameKeys(await retry(() => nodeStore.fetchChildren(parentId)), exceptId)
}

function assertUsableName(name: string, taken: ReadonlySet<string>) {
  const problem = nameProblem(name)
  if (problem) throw new UserError(problem)
  if (taken.has(nameKey(name))) throw new UserError(t('files.nameTaken'))
}

async function postFolder(parentId: string | null, metadata: NodeMetadata, signal?: AbortSignal): Promise<Node> {
  signal?.throwIfAborted()
  const vault = getVault()
  const id = newId()
  const key = generateNodeKey()
  const body: CreateFolderRequest = {
    id,
    parent_id: parentId,
    vault_version: vault.vaultVersion,
    key_envelope: toBase64Url(await sealNodeKey(vault.vaultKey, key, vault.userId, id)),
    meta_envelope: toBase64Url(await sealMetadata(key, metadata, id)),
  }
  return retry(() => api.post<Node>('/nodes', body, signal && { signal }))
}

export async function createFolder(parentId: string | null, name: string, signal?: AbortSignal): Promise<FileItem> {
  assertUsableName(name, await takenNames(parentId))
  const [item] = await nodeStore.apply([await postFolder(parentId, { name }, signal)])
  return item as FileItem
}

type Change = Omit<PatchNodeRequest, 'revision'>

/** Applies a change to the latest revision; build is called again when another device was faster. */
async function patch(item: FileItem, build: (latest: FileItem) => Promise<Change | null>): Promise<FileItem> {
  let latest = item
  for (let attempt = 1; ; attempt++) {
    const change = await build(latest)
    if (!change) {
      const [unchanged] = await nodeStore.apply([latest.node])
      return unchanged as FileItem
    }
    const body: PatchNodeRequest = { revision: latest.node.revision, ...change }
    try {
      const [updated] = await nodeStore.apply([await retry(() => api.patch<Node>(`/nodes/${item.id}`, body))])
      return updated as FileItem
    } catch (error) {
      if (isMissing(error)) nodeStore.remove([item.id])
      if (!isConflict(error) || attempt >= ATTEMPTS) throw error
      const current = await nodeStore.fetchItem(item.id)
      if (current.node.trashed_at !== null) {
        nodeStore.invalidate()
        throw new UserError(t('files.itemInTrash'))
      }
      // With an unchanged revision the server refused the change itself.
      if (current.node.revision === latest.node.revision) throw error
      latest = current
    }
  }
}

async function sealed(item: ReadableItem, metadata: NodeMetadata): Promise<string> {
  return toBase64Url(await sealMetadata(item.key, metadata, item.id))
}

function readable(item: FileItem): ReadableItem {
  if (!item.readable) throw new UserError(t('files.itemUnreadable'))
  return item
}

export async function rename(item: ReadableItem, name: string): Promise<FileItem> {
  assertUsableName(name, await takenNames(item.parentId, item.id))
  return patch(item, async (current) => {
    const latest = readable(current)
    if (latest.meta.name === name) return null
    if (latest.meta.name !== item.meta.name) {
      await nodeStore.apply([latest.node])
      throw new UserError(t('files.renamedElsewhere', { name: latest.label }))
    }
    return { meta_envelope: await sealed(latest, { ...latest.meta, name }) }
  })
}

export async function setDescription(item: ReadableItem, description: string): Promise<FileItem> {
  return patch(item, async (current) => {
    const latest = readable(current)
    const before = latest.meta.description ?? ''
    if (before === description) return null
    if (before !== (item.meta.description ?? '')) {
      await nodeStore.apply([latest.node])
      throw new UserError(t('files.descriptionChangedElsewhere'))
    }
    return { meta_envelope: await sealed(latest, { ...latest.meta, description }) }
  })
}

export const setStarred = (item: FileItem, starred: boolean) =>
  patch(item, (latest) => Promise.resolve(latest.node.starred === starred ? null : { starred }))

export interface BatchResult {
  done: FileItem[]
  failed: { item: FileItem; error: unknown }[]
  /** Items that got a number because their name was taken. */
  renamed: number
}

async function batch(items: readonly FileItem[], work: (item: FileItem) => Promise<FileItem | null>): Promise<BatchResult> {
  const result: BatchResult = { done: [], failed: [], renamed: 0 }
  await forEachLimit(items, PARALLEL, async (item) => {
    try {
      const done = await work(item)
      if (done?.readable && item.readable && done.meta.name !== item.meta.name) result.renamed++
      result.done.push(done ?? item)
    } catch (error) {
      result.failed.push({ item, error })
    }
  })
  return result
}

export const starAll = (items: readonly FileItem[], starred: boolean) => batch(items, (item) => setStarred(item, starred))

/** Reserves a free name at once, so that parallel work cannot pick the same one. */
function reserveName(name: string, taken: Set<string>): string {
  const free = uniqueName(name, taken)
  taken.add(nameKey(free))
  return free
}

/** Leaves out items inside a folder that is selected too, because they follow it. */
export async function withoutNested(items: readonly FileItem[]): Promise<FileItem[]> {
  if (items.every((item) => item.parentId === items[0]?.parentId)) return [...items]
  const selected = new Set(items.map((item) => item.id))
  const parents = new Map(items.map((item) => [item.id, Promise.resolve(item.parentId)]))
  const parentOf = (id: string) => {
    const parent = parents.get(id) ?? retry(() => nodeStore.fetchItem(id)).then((item) => item.parentId)
    parents.set(id, parent)
    return parent
  }
  const outer: FileItem[] = []
  for (const item of items) {
    const passed = new Set([item.id])
    let ancestor = item.parentId
    while (ancestor !== null && !passed.has(ancestor) && !selected.has(ancestor)) {
      passed.add(ancestor)
      ancestor = await parentOf(ancestor)
    }
    if (ancestor === null || passed.has(ancestor)) outer.push(item)
  }
  return outer
}

export async function moveAll(items: readonly FileItem[], parentId: string | null): Promise<BatchResult> {
  const outer = await withoutNested(items)
  const taken = await takenNames(parentId)
  return batch(outer.filter((item) => item.parentId !== parentId), async (item) => {
    let wanted = item.readable ? item.meta.name : ''
    let free = item.readable ? reserveName(wanted, taken) : ''
    return patch(item, async (latest) => {
      if (latest.parentId === parentId) return null
      const change: Change = { parent_id: parentId }
      if (!latest.readable) return change
      if (latest.meta.name !== wanted) {
        wanted = latest.meta.name
        free = reserveName(wanted, taken)
      }
      if (free !== wanted) change.meta_envelope = await sealed(latest, { ...latest.meta, name: free })
      return change
    })
  })
}

/** Shared by all trees, because a selection can hold many folders. */
const listings = new Semaphore(PARALLEL)

export interface TreeNode {
  item: FileItem
  children: TreeNode[]
  /** Where the content comes from, when it is not a file of this account. */
  file?: RemoteFile | null
}

/** Reads a folder completely before anything is written, so a copy into itself stays finite. */
export async function loadTree(item: FileItem, signal?: AbortSignal): Promise<TreeNode> {
  const seen = new Set<string>()
  const failed = new AbortController()
  const stop = signal ? AbortSignal.any([signal, failed.signal]) : failed.signal
  const visit = async (current: FileItem): Promise<TreeNode> => {
    stop.throwIfAborted()
    if (seen.has(current.id)) throw new UserError(t('files.folderStructureDamaged'))
    seen.add(current.id)
    if (current.kind !== 'folder') return { item: current, children: [] }
    const children = await listings.use(() => retry(() => nodeStore.fetchChildren(current.id, stop)), stop)
    return { item: current, children: await Promise.all(children.map(visit)) }
  }
  try {
    return await visit(item)
  } catch (error) {
    failed.abort(error)
    throw error
  }
}

/** Copies exactly this version; the server refuses when the file has other content by now. */
export async function copyVersion(source: ReadableItem, id: string, parentId: string | null, name: string): Promise<Node> {
  const vault = getVault()
  const { content } = source.node
  if (!content) throw new UserError(t('files.noContent'))
  const key = generateNodeKey()
  const contentKey = await openContentKey(source.key, fromBase64Url(content.key_envelope), source.id, content.id)
  const body: CopyNodeRequest = {
    id,
    parent_id: parentId,
    content_id: content.id,
    vault_version: vault.vaultVersion,
    key_envelope: toBase64Url(await sealNodeKey(vault.vaultKey, key, vault.userId, id)),
    meta_envelope: toBase64Url(await sealMetadata(key, { ...source.meta, name }, id)),
    content_key_envelope: toBase64Url(await sealContentKey(key, contentKey, id, content.id)),
  }
  return retry(() => api.post<Node>(`/nodes/${source.id}/copy`, body))
}

async function copyFile(item: ReadableItem, parentId: string | null, name: string): Promise<Node> {
  let source = item
  for (let attempt = 1; ; attempt++) {
    try {
      return await copyVersion(source, newId(), parentId, name)
    } catch (error) {
      if (!isConflict(error) || attempt >= ATTEMPTS) throw error
      const latest = readable(await nodeStore.fetchItem(source.id))
      if (latest.node.content?.id === source.node.content?.id) throw error
      source = latest
    }
  }
}

interface CopyResult extends BatchResult {
  /** Items inside copied folders that are missing from the copy, with everything below them. */
  skipped: number
}

const countTree = ({ children }: TreeNode): number => children.reduce((sum, child) => sum + countTree(child), 1)

export async function copyAll(items: readonly FileItem[], parentId: string | null): Promise<CopyResult> {
  const outer = await withoutNested(items)
  const taken = await takenNames(parentId)
  let skipped = 0
  const copyTree = async ({ item, children }: TreeNode, target: string | null, name: string): Promise<Node> => {
    const source = readable(item)
    if (source.kind === 'file') return copyFile(source, target, name)
    const folder = await postFolder(target, { ...source.meta, name })
    await forEachLimit(children, PARALLEL, async (child) => {
      try {
        await copyTree(child, folder.id, child.item.readable ? child.item.meta.name : '')
      } catch {
        skipped += countTree(child)
      }
    })
    return folder
  }
  const result = await batch(outer, async (item) => {
    const tree = await loadTree(readable(item))
    const node = await copyTree(tree, parentId, reserveName(readable(item).meta.name, taken))
    const [copy] = await nodeStore.apply([node])
    return copy as FileItem
  })
  nodeStore.invalidate()
  return { ...result, skipped }
}

export async function trashAll(items: readonly FileItem[]): Promise<BatchResult> {
  const result = await batch(await withoutNested(items), async (item) => {
    try {
      await retry(() => api.post<Node>(`/nodes/${item.id}/trash`))
    } catch (error) {
      if (!isMissing(error)) throw error
    }
    return null
  })
  nodeStore.remove(result.done.map((item) => item.id))
  nodeStore.invalidate()
  return result
}

export async function restoreAll(items: readonly FileItem[]): Promise<BatchResult> {
  const result: BatchResult = { done: [], failed: [], renamed: 0 }
  const takenIn = new Map<string | null, Set<string>>()
  // One after another, because restored items can take each other's name.
  for (const item of items) {
    try {
      const node = await retry(() => api.post<Node>(`/nodes/${item.id}/restore`))
      nodeStore.remove([item.id])
      const [restored] = await nodeStore.apply([node])
      result.done.push(restored as FileItem)
      if (!restored?.readable) continue
      const taken = takenIn.get(restored.parentId) ?? (await takenNames(restored.parentId, restored.id))
      takenIn.set(restored.parentId, taken)
      const name = reserveName(restored.meta.name, taken)
      if (name === restored.meta.name) continue
      await patch(restored, async (latest) => ({ meta_envelope: await sealed(readable(latest), { ...readable(latest).meta, name }) }))
      result.renamed++
    } catch (error) {
      result.failed.push({ item, error })
    }
  }
  nodeStore.invalidate()
  return result
}

export async function deleteAll(items: readonly FileItem[]): Promise<BatchResult> {
  const result = await batch(items, async (item) => {
    try {
      await retry(() => api.delete(`/nodes/${item.id}`, { timeout: DELETE_TIMEOUT }))
    } catch (error) {
      if (!isMissing(error)) throw error
    }
    return null
  })
  nodeStore.remove(result.done.map((item) => item.id))
  return result
}

/** Deletes only what the user saw: items that were in the trash at this time. */
export async function emptyTrash(before: number): Promise<void> {
  await retry(() => api.post('/trash/empty', { before }, { timeout: DELETE_TIMEOUT }))
  nodeStore.invalidate()
}
