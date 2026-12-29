import { api, ApiError } from '@/services/api/client'
import type { Node, NodesResponse, NodeView } from '@/services/api/types'
import { getVault, onVaultChange, peekVault, type Vault } from '@/services/vault/session'
import { withRetry } from '@/utils/retry'
import { decryptNode, type FileItem, updateItem } from './item'

export type NodeQuery =
  | { type: 'folder'; parentId: string | null }
  | { type: 'view'; view: NodeView }
  /** The folder with its ancestors, starting at the root. */
  | { type: 'path'; folderId: string }

export interface QueryState {
  status: 'loading' | 'ready' | 'error'
  items: readonly FileItem[]
  error: unknown
}

type Change = (items: readonly FileItem[]) => readonly FileItem[]

interface Entry {
  query: NodeQuery
  state: QueryState
  listeners: Set<() => void>
  loading: AbortController | null
  /** Changes made while a request was on its way, whose answer may not include them yet. */
  pending: Change[]
  /** When the listeners last heard of a change, and the timer for the changes since then. */
  notified: number
  notifying: ReturnType<typeof setTimeout> | null
  expiry: ReturnType<typeof setTimeout> | undefined
}

const DECRYPT_BATCH = 500
const MAX_DEPTH = 1000
/** Lists follow a long upload in steps, because each update sorts and renders them. */
const NOTIFY_INTERVAL = 300
/** How long a list that is not on screen stays in memory. */
const KEEP_TIME = 60_000
const initial: QueryState = { status: 'loading', items: [], error: null }

export function queryKey(query: NodeQuery): string {
  switch (query.type) {
    case 'folder':
      return `folder:${query.parentId ?? 'root'}`
    case 'view':
      return `view:${query.view}`
    case 'path':
      return `path:${query.folderId}`
  }
}

function belongs(query: NodeQuery, { node }: FileItem): boolean {
  if (query.type === 'folder') return node.trashed_at === null && node.parent_id === query.parentId
  if (query.type === 'path') return false
  if (query.view === 'trash') return node.trashed_at !== null
  if (node.trashed_at !== null) return false
  return query.view === 'all' || (query.view === 'starred' ? node.starred : node.kind === 'file')
}

function upsert(query: NodeQuery, changed: ReadonlyMap<string, FileItem>): Change {
  return (items) => {
    const seen = new Set<string>()
    const kept = items.flatMap((item) => {
      const next = changed.get(item.id)
      if (!next) return [item]
      seen.add(item.id)
      if (next.node.revision < item.node.revision) return [item]
      return query.type === 'path' || belongs(query, next) ? [next] : []
    })
    const added = Array.from(changed.values()).filter((item) => !seen.has(item.id) && belongs(query, item))
    return [...added, ...kept]
  }
}

/** Decrypted nodes, kept in memory only and dropped when the vault is locked. */
class NodeStore {
  private readonly entries = new Map<string, Entry>()
  private readonly cache = new Map<string, FileItem>()
  private readonly watchers = new Set<() => void>()
  private vault: Vault | null = null

  constructor() {
    onVaultChange(() => {
      const vault = peekVault()
      if (vault?.vaultKey === this.vault?.vaultKey) return
      this.vault = vault
      this.cache.clear()
      for (const [key, entry] of this.entries) {
        entry.loading?.abort()
        entry.loading = null
        entry.pending = []
        this.update(entry, initial)
        if (entry.listeners.size === 0) this.entries.delete(key)
        else if (vault) void this.load(entry)
      }
    })
  }

  private async decryptOne(vault: Vault, node: Node): Promise<FileItem> {
    const known = this.cache.get(node.id)
    if (known?.node.key_envelope === node.key_envelope && known.node.meta_envelope === node.meta_envelope) {
      const size = known.node.content?.id === node.content?.id ? known.size : undefined
      if (size !== undefined) {
        const modified = known.readable ? (known.meta.modified ?? node.updated_at) : node.updated_at
        const item = updateItem(known, { node, parentId: node.parent_id, modified })
        this.cache.set(node.id, item)
        return item
      }
    }
    const item = await decryptNode(vault, node)
    if (peekVault()?.vaultKey === vault.vaultKey) this.cache.set(node.id, item)
    return item
  }

  async decrypt(nodes: readonly Node[]): Promise<FileItem[]> {
    const vault = getVault()
    this.vault = vault
    const items: FileItem[] = []
    for (let start = 0; start < nodes.length; start += DECRYPT_BATCH) {
      const batch = nodes.slice(start, start + DECRYPT_BATCH)
      items.push(...(await Promise.all(batch.map((node) => this.decryptOne(vault, node)))))
    }
    return items
  }

  async fetchChildren(parentId: string | null, signal?: AbortSignal): Promise<FileItem[]> {
    const { nodes } = await api.get<NodesResponse>('/nodes', { query: { parent: parentId ?? 'root' }, ...(signal && { signal }) })
    return this.decrypt(nodes)
  }

  async fetchItem(id: string, signal?: AbortSignal): Promise<FileItem> {
    const [item] = await this.decrypt([await api.get<Node>(`/nodes/${id}`, signal && { signal })])
    return item as FileItem
  }

  private async fetchPath(folderId: string, signal: AbortSignal): Promise<FileItem[]> {
    const path: FileItem[] = []
    let id: string | null = folderId
    while (id !== null) {
      const known: FileItem | undefined = path.length > 0 ? this.cache.get(id) : undefined
      const item: FileItem = known ?? (await this.fetchItem(id, signal))
      if (item.kind !== 'folder' || item.node.trashed_at !== null) {
        throw new ApiError(404, 'not_found', 'This folder is not available.')
      }
      path.unshift(item)
      if (path.length > MAX_DEPTH) throw new Error('The folder path is too long')
      id = item.parentId
    }
    return path
  }

  private fetchQuery(query: NodeQuery, signal: AbortSignal): Promise<FileItem[]> {
    if (query.type === 'folder') return this.fetchChildren(query.parentId, signal)
    if (query.type === 'path') return this.fetchPath(query.folderId, signal)
    return api
      .get<NodesResponse>('/nodes', { query: { view: query.view }, signal })
      .then(({ nodes }) => this.decrypt(nodes))
  }

  private notify(entry: Entry) {
    if (entry.notifying) clearTimeout(entry.notifying)
    entry.notifying = null
    entry.notified = Date.now()
    entry.listeners.forEach((listener) => listener())
  }

  private update(entry: Entry, state: QueryState) {
    entry.state = state
    this.notify(entry)
  }

  private updateSoon(entry: Entry, state: QueryState) {
    entry.state = state
    if (entry.notifying) return
    const wait = entry.notified + NOTIFY_INTERVAL - Date.now()
    if (wait <= 0) this.notify(entry)
    else entry.notifying = setTimeout(() => this.notify(entry), wait)
  }

  private async load(entry: Entry): Promise<void> {
    entry.loading?.abort()
    const loading = new AbortController()
    entry.loading = loading
    entry.pending = []
    if (entry.state.status === 'error') this.update(entry, initial)
    try {
      const { signal } = loading
      const fetched = await withRetry(() => this.fetchQuery(entry.query, signal), { signal, attempts: 1, patient: true })
      if (loading.signal.aborted) return
      const items = entry.pending.reduce<readonly FileItem[]>((list, change) => change(list), fetched)
      this.update(entry, { status: 'ready', items, error: null })
    } catch (error) {
      if (loading.signal.aborted) return
      const gone = error instanceof ApiError && error.status === 404
      // A failed refresh keeps showing what was already loaded.
      if (entry.state.status !== 'ready' || gone) this.update(entry, { status: 'error', items: [], error })
    } finally {
      if (entry.loading === loading) {
        entry.loading = null
        entry.pending = []
      }
    }
  }

  private entry(query: NodeQuery): Entry {
    const key = queryKey(query)
    let entry = this.entries.get(key)
    if (!entry) {
      entry = { query, state: initial, listeners: new Set(), loading: null, pending: [], notified: 0, notifying: null, expiry: undefined }
      this.entries.set(key, entry)
    }
    return entry
  }

  getState(query: NodeQuery): QueryState {
    return this.entries.get(queryKey(query))?.state ?? initial
  }

  subscribe(query: NodeQuery, listener: () => void): () => void {
    const entry = this.entry(query)
    clearTimeout(entry.expiry)
    entry.listeners.add(listener)
    if (entry.listeners.size === 1) void this.load(entry)
    return () => {
      entry.listeners.delete(listener)
      if (entry.listeners.size > 0) return
      clearTimeout(entry.expiry)
      entry.expiry = setTimeout(() => this.forget(entry), KEEP_TIME)
    }
  }

  private forget(entry: Entry) {
    const key = queryKey(entry.query)
    if (this.entries.get(key) !== entry || entry.listeners.size > 0) return
    entry.loading?.abort()
    this.entries.delete(key)
    const used = new Set(Array.from(this.entries.values()).flatMap(({ state }) => state.items.map(({ id }) => id)))
    for (const id of this.cache.keys()) if (!used.has(id)) this.cache.delete(id)
  }

  reload(query: NodeQuery): void {
    void this.load(this.entry(query))
  }

  /** Calls the listener after changes and refreshes, for data that is derived from many nodes. */
  watch(listener: () => void): () => void {
    this.watchers.add(listener)
    return () => {
      this.watchers.delete(listener)
    }
  }

  /** Refreshes everything on screen and forgets the rest. */
  invalidate(): void {
    this.watchers.forEach((listener) => listener())
    for (const [key, entry] of this.entries) {
      if (entry.listeners.size > 0) void this.load(entry)
      else this.entries.delete(key)
    }
  }

  private change(build: (query: NodeQuery) => Change) {
    for (const entry of this.entries.values()) {
      const change = build(entry.query)
      if (entry.loading) entry.pending.push(change)
      if (entry.state.status === 'ready') this.updateSoon(entry, { ...entry.state, items: change(entry.state.items) })
    }
    this.watchers.forEach((listener) => listener())
  }

  /** Shows nodes returned by the server without another request. */
  async apply(nodes: readonly Node[]): Promise<FileItem[]> {
    const items = await this.decrypt(nodes)
    const changed = new Map(items.map((item) => [item.id, item]))
    this.change((query) => upsert(query, changed))
    return items
  }

  remove(ids: readonly string[]): void {
    const removed = new Set(ids)
    ids.forEach((id) => this.cache.delete(id))
    this.change(() => (items) => items.filter((item) => !removed.has(item.id)))
  }
}

export const nodeStore = new NodeStore()
