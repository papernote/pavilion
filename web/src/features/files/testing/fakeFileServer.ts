import { vi } from 'vitest'
import type {
  CommitUploadRequest,
  Content,
  CopyNodeRequest,
  CreateFolderRequest,
  CreateSafeRequest,
  CreateUploadRequest,
  DeleteExactRequest,
  Node,
  PatchNodeRequest,
  ReplaceSafeHeaderRequest,
  SafeWithIndex,
  SaveSafeIndexRequest,
  Upload,
} from '@/services/api/types'
import {
  type Bytes,
  contentLayout,
  encryptChunk,
  encryptedSize,
  generateNodeKey,
  newId,
  type NodeMetadata,
  prepareUpload,
  recordsRoot,
  sealManifest,
  sealMetadata,
  sealNodeKey,
  sha256,
  toBase64Url,
  toHex,
} from '@/services/crypto'
import { FakeIndexedDb, FakeKeyRange } from '@/services/crypto/testing/fakeIndexedDb'
import { getVault } from '@/services/vault/session'

/** Flips one bit, because a fixed value could equal the random byte that is already there. */
export function damageByte(bytes: Bytes | undefined, index: number): void {
  const byte = bytes?.[index]
  if (!bytes || byte === undefined) throw new Error('Nothing to damage')
  bytes[index] = byte ^ 1
}

export interface SentRequest {
  method: string
  path: string
  body: unknown
}

type Failure = 'network' | 'lost-answer' | 'cut-off' | { status: number; code: string; message?: string }

interface Rule {
  method: string
  path: RegExp
  failure: Failure
  times: number
}

interface FakeSafe extends SafeWithIndex {
  /** Every stored block; those in the index are listed in saved. */
  blocks: Map<string, Bytes>
  saved: Set<string>
  /** The latest save, which may be repeated. */
  last: string
}

const TEST_CHUNK_SIZE = 65536
const SAFE_RECORD_SIZE = 1048576 + 28

class Refusal extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string) {
    super(code)
    this.status = status
    this.code = code
  }
}

const conflict = () => new Refusal(409, 'conflict')
const missing = () => new Refusal(404, 'not_found')

/** Holds ciphertext in memory and follows the API contract, including retries and revisions. */
export class FakeFileServer {
  readonly nodes = new Map<string, Node>()
  readonly uploads = new Map<string, CreateUploadRequest>()
  readonly chunks = new Map<string, Map<number, Bytes>>()
  readonly safes = new Map<string, FakeSafe>()
  maxFileBytes = 0
  /** What the server would count for a shorter time in the trash. */
  expiredItems = 0
  readonly requests: SentRequest[] = []
  /** Every record body in the order it was sent, also for requests that failed. */
  readonly sentRecords: { index: number; record: Bytes }[] = []
  /** Runs before each request, for example to hold it back or to change something meanwhile. */
  before: ((request: SentRequest) => void | Promise<void>) | null = null
  private readonly rules: Rule[] = []
  private clock = 1_700_000_000_000

  install() {
    vi.stubGlobal('fetch', this.fetch)
    vi.stubGlobal('indexedDB', new FakeIndexedDb())
    vi.stubGlobal('IDBKeyRange', FakeKeyRange)
    const held = new Set<string>()
    const request = async (name: string, options: unknown, work?: (lock: object | null) => Promise<unknown>) => {
      const run = (work ?? options) as (lock: object | null) => Promise<unknown>
      if (held.has(name)) return run(null)
      held.add(name)
      try {
        return await run({})
      } finally {
        held.delete(name)
      }
    }
    Object.defineProperty(navigator, 'locks', { configurable: true, value: { request } })
    return this
  }

  fail(method: string, path: RegExp, failure: Failure, times = 1) {
    this.rules.push({ method, path, failure, times })
  }

  count(method: string, path: RegExp) {
    return this.requests.filter((request) => request.method === method && path.test(request.path)).length
  }

  children(parentId: string | null) {
    return Array.from(this.nodes.values()).filter((node) => node.parent_id === parentId && node.trashed_at === null)
  }

  private readonly fetch = async (input: string, init: RequestInit = {}): Promise<Response> => {
    const url = new URL(input, 'https://pavilion.test')
    const path = url.pathname.replace('/api/v1', '')
    const method = init.method ?? 'GET'
    const { body, signal } = init
    const parsed: unknown = typeof body === 'string' ? JSON.parse(body) : body
    const sent: SentRequest = { method, path: path + url.search, body: parsed }
    this.requests.push(sent)
    const record = /\/chunks\/(\d+)$/.exec(path)
    if (method === 'PUT' && record) this.sentRecords.push({ index: Number(record[1]), record: (parsed as Bytes).slice() })
    const aborted = new Promise<never>((_, reject) => {
      signal?.addEventListener('abort', () => reject(signal.reason as Error))
    })
    aborted.catch(() => undefined)
    await Promise.race([this.before?.(sent), aborted])
    signal?.throwIfAborted()
    const rule = this.rules.find((entry) => entry.times > 0 && entry.method === method && entry.path.test(sent.path))
    if (rule) rule.times--
    if (rule?.failure === 'network') throw new TypeError('Failed to fetch')
    if (typeof rule?.failure === 'object') return this.refuse(rule.failure.status, rule.failure.code, rule.failure.message)
    const response = await this.answer(method, path, url.searchParams, parsed, new Headers(init.headers))
    if (rule?.failure === 'lost-answer') throw new TypeError('Failed to fetch')
    if (rule?.failure === 'cut-off') return new Response((await response.text()).slice(0, -10))
    return response
  }

  private refuse(status: number, code: string, message = code) {
    return new Response(JSON.stringify({ error: { code, message } }), { status })
  }

  private async answer(method: string, path: string, query: URLSearchParams, body: unknown, headers: Headers) {
    try {
      const result = await this.route(method, path, query, body, headers)
      if (result === undefined) return new Response(null, { status: 204 })
      return result instanceof Uint8Array
        ? new Response(result as Bytes)
        : new Response(JSON.stringify(result), { status: 200 })
    } catch (error) {
      if (error instanceof Refusal) return this.refuse(error.status, error.code)
      throw error
    }
  }

  private async route(method: string, path: string, query: URLSearchParams, body: unknown, headers: Headers): Promise<unknown> {
    const [, area, id = '', action, , , index] = path.split('/')
    if (area === 'trash' && id === 'cleanup') {
      if (method === 'GET') return { items: this.expiredItems }
      if ((body as { items: number }).items < this.expiredItems) throw conflict()
      return undefined
    }
    if (area === 'trash') {
      const { before } = (body ?? {}) as { before?: number }
      if (before === undefined) throw new Refusal(400, 'bad_request')
      Array.from(this.nodes.values())
        .filter((node) => node.trashed_at !== null && node.trashed_at <= before)
        .forEach((node) => this.purge(node.id))
      return undefined
    }
    if (area === 'uploads') return this.routeUploads(method, id, action, path.split('/')[4], body, headers)
    if (area === 'safes') return this.routeSafes(method, id, action, path.split('/')[4] ?? '', body, headers)
    if (area !== 'nodes') return {}
    if (method === 'POST' && id === 'delete-exact') return { deleted: this.deleteExact(body as DeleteExactRequest) }
    if (method === 'GET' && !id) return { nodes: this.list(query) }
    if (method === 'GET' && id === 'sizes') {
      const folders = this.list(query).filter((node) => node.kind === 'folder')
      return { sizes: folders.map((node) => ({ id: node.id, size: this.sizeOf(node, query.get('view') === 'trash') })) }
    }
    if (method === 'POST' && !id) return this.createFolder(body as CreateFolderRequest)
    const node = this.nodes.get(id)
    if (!node) throw missing()
    if (method === 'GET' && action === 'content') {
      const record = this.chunks.get(path.split('/')[4] ?? '')?.get(Number(index))
      if (!record || node.content?.id !== path.split('/')[4]) throw missing()
      return record
    }
    if (method === 'GET') return node
    if (method === 'DELETE') {
      if (node.trashed_at === null) throw conflict()
      this.purge(id)
      return undefined
    }
    if (method === 'PATCH') return this.patch(node, body as PatchNodeRequest)
    if (action === 'copy') return this.copy(node, body as CopyNodeRequest)
    if (action === 'trash') return node.trashed_at === null ? this.save({ ...node, trashed_at: this.now() }) : node
    if (action === 'restore') {
      const parent = node.parent_id === null ? null : this.nodes.get(node.parent_id)
      const available = parent === null || parent?.trashed_at === null
      return this.save({ ...node, trashed_at: null, parent_id: available ? node.parent_id : null })
    }
    throw new Error(`Unexpected request ${method} ${path}`)
  }

  private deleteExact({ nodes }: DeleteExactRequest): string[] {
    return nodes.flatMap(({ id, revision }) => {
      const node = this.nodes.get(id)
      if (!node) return id
      const isEmpty = !Array.from(this.nodes.values()).some((other) => other.parent_id === id)
      if (!this.isLive(node) || node.revision !== revision || !isEmpty) return []
      this.nodes.delete(id)
      return id
    })
  }

  private async routeSafes(method: string, id: string, action: string | undefined, block: string, body: unknown, headers: Headers): Promise<unknown> {
    if (method === 'GET' && !id) {
      const safes = Array.from(this.safes.values(), ({ header, revision, ...safe }) => ({ id: safe.id, header, revision }))
      return { safes, max_file_bytes: this.maxFileBytes }
    }
    if (method === 'POST' && !id) {
      const { id: newSafeId, header, index_envelope, vault_version } = body as CreateSafeRequest
      const known = this.safes.get(newSafeId)
      if (known && (known.header !== header || known.index_envelope !== index_envelope)) throw conflict()
      this.checkVault(vault_version)
      const safe = known ?? { id: newSafeId, header, index_envelope, revision: 1, blocks: new Map<string, Bytes>(), saved: new Set<string>(), last: '' }
      this.safes.set(newSafeId, safe)
      return { id: newSafeId, header, revision: safe.revision }
    }
    const safe = this.safes.get(id)
    if (!safe) throw missing()
    if (action === 'blocks' && method === 'GET') {
      const record = safe.blocks.get(block)
      if (!record || !safe.saved.has(block)) throw missing()
      return record
    }
    if (action === 'blocks') {
      const record = (body as Bytes).slice()
      if (record.length !== SAFE_RECORD_SIZE || toHex(await sha256(record)) !== headers.get('X-Chunk-SHA256')) throw new Refusal(400, 'bad_request')
      safe.blocks.set(block, record)
      return undefined
    }
    if (method === 'GET') return { id, header: safe.header, revision: safe.revision, index_envelope: safe.index_envelope }
    switch (action) {
      case 'index':
        return this.saveIndex(safe, body as SaveSafeIndexRequest)
      case 'header': {
        const { previous, header } = body as ReplaceSafeHeaderRequest
        if (safe.header !== previous && safe.header !== header) throw conflict()
        safe.header = header
        return undefined
      }
      case 'discard':
        for (const stored of (body as { blocks: string[] }).blocks) if (!safe.saved.has(stored)) safe.blocks.delete(stored)
        return undefined
      case 'delete':
        this.safes.delete(id)
        return undefined
    }
    throw new Error(`Unexpected request ${method} for a safe`)
  }

  private saveIndex(safe: FakeSafe, body: SaveSafeIndexRequest) {
    const { revision, index_envelope, add, remove } = body
    if (safe.last === JSON.stringify(body)) return { revision: safe.revision }
    if (revision !== safe.revision || add.some((id) => !safe.blocks.has(id) || safe.saved.has(id))) throw conflict()
    add.forEach((id) => safe.saved.add(id))
    for (const id of remove) {
      safe.saved.delete(id)
      safe.blocks.delete(id)
    }
    Object.assign(safe, { index_envelope, revision: revision + 1, last: JSON.stringify(body) })
    return { revision: safe.revision }
  }

  private now() {
    return this.clock++
  }

  private isLive(node: Node): boolean {
    if (node.trashed_at !== null) return false
    const parent = node.parent_id === null ? undefined : this.nodes.get(node.parent_id)
    return node.parent_id === null || (parent !== undefined && this.isLive(parent))
  }

  private sizeOf({ id, content }: Node, withTrashed: boolean): number {
    if (content) return content.encrypted_size - content.chunk_count * 28
    return Array.from(this.nodes.values())
      .filter((node) => node.parent_id === id && (withTrashed || node.trashed_at === null))
      .reduce((sum, node) => sum + this.sizeOf(node, withTrashed), 0)
  }

  private list(query: URLSearchParams): Node[] {
    const parent = query.get('parent')
    if (parent) {
      const folder = this.nodes.get(parent)
      if (parent !== 'root' && (folder?.kind !== 'folder' || !this.isLive(folder))) throw missing()
      return this.children(parent === 'root' ? null : parent)
    }
    const all = Array.from(this.nodes.values())
    if (query.get('view') === 'trash') return all.filter((node) => node.trashed_at !== null)
    const live = all.filter((node) => this.isLive(node))
    if (query.get('view') === 'starred') return live.filter((node) => node.starred)
    return query.get('view') === 'recent' ? live.filter((node) => node.kind === 'file') : live
  }

  private save(node: Node): Node {
    const saved = { ...node, revision: node.revision + 1, updated_at: this.now() }
    this.nodes.set(node.id, saved)
    return saved
  }

  private purge(id: string) {
    Array.from(this.nodes.values()).filter((node) => node.parent_id === id).forEach((node) => this.purge(node.id))
    this.nodes.delete(id)
  }

  private insert(node: Pick<Node, 'id' | 'parent_id' | 'kind' | 'key_envelope' | 'meta_envelope' | 'content'>): Node {
    if (node.parent_id !== null && this.nodes.get(node.parent_id)?.trashed_at !== null) throw conflict()
    const now = this.now()
    const created = { ...node, starred: false, revision: 1, created_at: now, updated_at: now, trashed_at: null }
    this.nodes.set(node.id, created)
    return created
  }

  private checkVault(version: number | undefined) {
    if (version !== getVault().vaultVersion) throw conflict()
  }

  private createFolder({ id, parent_id, key_envelope, meta_envelope, vault_version }: CreateFolderRequest) {
    const existing = this.nodes.get(id)
    if (existing) {
      if (existing.meta_envelope !== meta_envelope || existing.key_envelope !== key_envelope) throw conflict()
      return existing
    }
    this.checkVault(vault_version)
    return this.insert({ id, parent_id, kind: 'folder', key_envelope, meta_envelope, content: null })
  }

  private patch(node: Node, { revision, meta_envelope, parent_id, starred }: PatchNodeRequest) {
    if (revision !== node.revision || node.trashed_at !== null) throw conflict()
    for (let id = parent_id ?? null; id !== null; id = this.nodes.get(id)?.parent_id ?? null) {
      if (id === node.id) throw conflict()
    }
    return this.save({
      ...node,
      ...(meta_envelope !== undefined && { meta_envelope }),
      ...(parent_id !== undefined && { parent_id }),
      ...(starred !== undefined && { starred }),
    })
  }

  private copy(source: Node, body: CopyNodeRequest) {
    const existing = this.nodes.get(body.id)
    if (existing) return existing
    if (!source.content || source.content.id !== body.content_id) throw conflict()
    this.checkVault(body.vault_version)
    const { id, parent_id, key_envelope, meta_envelope, content_key_envelope } = body
    const content = { ...source.content, key_envelope: content_key_envelope }
    return this.insert({ id, parent_id, kind: 'file', key_envelope, meta_envelope, content })
  }

  private describe(upload: CreateUploadRequest): Upload {
    const received = Array.from(this.chunks.get(upload.content_id)?.keys() ?? []).sort((a, b) => a - b)
    return { ...upload, received, expires_at: this.clock + 1e9 }
  }

  private async routeUploads(method: string, id: string, action: string | undefined, index: string | undefined, body: unknown, headers: Headers) {
    if (method === 'GET' && !id) return { uploads: Array.from(this.uploads.values(), (upload) => this.describe(upload)) }
    if (method === 'POST' && !id) {
      const upload = body as CreateUploadRequest
      const known = this.uploads.get(upload.content_id)
      if (known && JSON.stringify(known) !== JSON.stringify(upload)) throw conflict()
      if (!known && this.chunks.has(upload.content_id)) throw conflict()
      this.uploads.set(upload.content_id, upload)
      if (!known) this.chunks.set(upload.content_id, new Map())
      return this.describe(upload)
    }
    if (method === 'POST' && action === 'commit') return this.commit(id, body as CommitUploadRequest)
    const upload = this.uploads.get(id)
    if (!upload) throw missing()
    if (method === 'GET') return this.describe(upload)
    if (method === 'DELETE') {
      this.uploads.delete(id)
      this.chunks.delete(id)
      return undefined
    }
    // Records from the fake database belong to another realm, and slice would keep that.
    const record = new Uint8Array(body as Bytes)
    if (toHex(await sha256(record)) !== headers.get('X-Chunk-SHA256')) throw new Refusal(400, 'bad_request')
    this.chunks.get(id)?.set(Number(index), record)
    return undefined
  }

  private async commit(id: string, body: CommitUploadRequest): Promise<Node> {
    const upload = this.uploads.get(id)
    if (!upload) {
      const committed = Array.from(this.nodes.values()).find((node) => node.content?.id === id)
      if (!committed) throw missing()
      return committed
    }
    const records = this.chunks.get(id) ?? new Map<number, Bytes>()
    const ordered = Array.from({ length: upload.chunk_count }, (_, index) => records.get(index))
    const hashes = await Promise.all(ordered.map((record) => (record ? sha256(record) : Promise.reject(conflict()))))
    if (toBase64Url(await recordsRoot(hashes)) !== body.records_root) throw conflict()
    const content: Content = {
      id,
      encrypted_size: upload.encrypted_size,
      chunk_size: upload.chunk_size,
      chunk_count: upload.chunk_count,
      key_envelope: body.content_key_envelope,
      manifest_envelope: body.manifest_envelope,
    }
    const node = this.nodes.get(upload.node_id)
    if (body.revision !== undefined) {
      if (node?.trashed_at !== null || node.revision !== body.revision) throw conflict()
      this.uploads.delete(id)
      return this.save({ ...node, meta_envelope: body.meta_envelope, content })
    }
    if (node || body.key_envelope === undefined) throw conflict()
    this.checkVault(body.vault_version)
    const { meta_envelope, key_envelope } = body
    const created = this.insert({ id: upload.node_id, parent_id: upload.parent_id, kind: 'file', key_envelope, meta_envelope, content })
    this.uploads.delete(id)
    return created
  }

  async addFolder(name: string, parentId: string | null = null): Promise<Node> {
    const vault = getVault()
    const id = newId()
    const key = generateNodeKey()
    return this.insert({
      id,
      parent_id: parentId,
      kind: 'folder',
      key_envelope: toBase64Url(await sealNodeKey(vault.vaultKey, key, vault.userId, id)),
      meta_envelope: toBase64Url(await sealMetadata(key, { name }, id)),
      content: null,
    })
  }

  async addFile(name: string, data: string | Bytes, parentId: string | null = null, details: Partial<NodeMetadata> = {}): Promise<Node> {
    const vault = getVault()
    const bytes = typeof data === 'string' ? new TextEncoder().encode(data) : data
    const node = { id: newId(), key: generateNodeKey() }
    const source = { size: bytes.length, modified: 1_700_000_000_000 }
    const { state, contentKey } = await prepareUpload(vault.vaultKey, vault, node, source, TEST_CHUNK_SIZE)
    const layout = contentLayout(state.contentId, bytes.length, TEST_CHUNK_SIZE)
    const records = new Map<number, Bytes>()
    const hashes: Bytes[] = []
    for (let index = 0; index < layout.chunkCount; index++) {
      const { record, hash } = await encryptChunk(contentKey, layout, index, bytes.slice(index * TEST_CHUNK_SIZE, (index + 1) * TEST_CHUNK_SIZE))
      records.set(index, record)
      hashes.push(hash)
    }
    this.chunks.set(state.contentId, records)
    const manifest = await sealManifest(contentKey, layout, hashes)
    const metadata: NodeMetadata = { name, mime: 'text/plain', ...source, ...details }
    return this.insert({
      id: node.id,
      parent_id: parentId,
      kind: 'file',
      key_envelope: toBase64Url(state.nodeKeyEnvelope),
      meta_envelope: toBase64Url(await sealMetadata(node.key, metadata, node.id)),
      content: {
        id: state.contentId,
        encrypted_size: encryptedSize(layout),
        chunk_size: TEST_CHUNK_SIZE,
        chunk_count: layout.chunkCount,
        key_envelope: toBase64Url(state.contentKeyEnvelope),
        manifest_envelope: toBase64Url(manifest.envelope),
      },
    })
  }

  update(id: string, change: Partial<Node>) {
    const node = this.nodes.get(id)
    if (!node) throw new Error('Unknown node')
    return this.save({ ...node, ...change })
  }
}
