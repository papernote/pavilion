import { vi } from 'vitest'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import type * as Api from '@/services/api/types'
import { createAccountKey, fromBase64Url, generateVaultKey, newId, toBase64Url } from '@/services/crypto'
import { getVault, peekVault, setVault, type Vault } from '@/services/vault/session'

export interface Account {
  id: string
  username: string
  vault: Vault
}

interface StoredShare {
  ownerId: string
  request: Api.CreateShareRequest
  createdAt: number
}

export interface SentRequest {
  method: string
  url: string
  headers: string
  body: unknown
}

class Refusal extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string) {
    super(code)
    this.status = status
    this.code = code
  }
}

export async function createAccount(username: string, letter: string): Promise<Account> {
  const id = letter.repeat(32)
  const vaultKey = generateVaultKey()
  const { account } = await createAccountKey(vaultKey, id)
  return {
    id,
    username,
    vault: { userId: id, vaultKey, vaultVersion: 1, accountKeyPair: account, accountPublicKey: account.publicKey },
  }
}

const defaults: Api.ServerSettings = {
  external_api_enabled: false,
  registration_open: false,
  public_links_enabled: true,
  max_link_ttl_days: 0,
  default_quota_bytes: 0,
  max_file_bytes: 0,
  backup_interval_hours: 24,
  backup_keep: 7,
  trash_never_allowed: true,
  trash_quota_percent: 100,
}

/** Implements the server API; the active vault decides who is signed in. */
export class FakeShareServer {
  readonly files = new FakeFileServer()
  readonly shares = new Map<string, StoredShare>()
  readonly requests: SentRequest[] = []
  readonly events: Api.AccountEvent[] = []
  settings = { ...defaults }
  tokens: Api.Token[] = []
  invites: Api.Invite[] = []
  backups: Api.Backup[] = []
  users: Api.AdminUser[] = []
  /** What unlocked links have to send; a new value ends the access of all visitors. */
  linkAccess = 'first-access'
  maxShareItems = 2000
  /** Changes an answer, as a hostile server could. */
  tamper: ((path: string, answer: unknown) => unknown) | null = null
  private readonly accounts: Account[]

  constructor(...accounts: Account[]) {
    this.accounts = accounts
  }

  install() {
    vi.stubGlobal('fetch', this.fetch)
    return this
  }

  async as<T>(account: Account, work: () => Promise<T>): Promise<T> {
    const previous = peekVault()
    setVault(account.vault)
    try {
      return await work()
    } finally {
      setVault(previous)
    }
  }

  sent(method: string, path: string | RegExp): SentRequest[] {
    return this.requests.filter(
      (request) => request.method === method && (typeof path === 'string' ? request.url === `/api/v1${path}` : path.test(request.url)),
    )
  }

  private readonly fetch = async (input: string, init: RequestInit = {}): Promise<Response> => {
    const method = init.method ?? 'GET'
    const body: unknown = typeof init.body === 'string' ? JSON.parse(init.body) : init.body
    const headers = JSON.stringify(Array.from(new Headers(init.headers)))
    this.requests.push({ method, url: input, headers, body })
    const url = new URL(input, 'https://pavilion.test')
    const path = url.pathname.replace('/api/v1', '')
    try {
      const plain = await Promise.resolve(this.route(method, path, url.searchParams, body))
      const result = this.tamper ? this.tamper(path, plain) : plain
      if (result === undefined) return new Response(null, { status: 204 })
      return result instanceof Uint8Array ? new Response(result as Uint8Array<ArrayBuffer>) : Response.json(result)
    } catch (error) {
      if (!(error instanceof Refusal)) throw error
      return Response.json({ error: { code: error.code, message: error.code } }, { status: error.status })
    }
  }

  private account(id: string): Account {
    const account = this.accounts.find((entry) => entry.id === id)
    if (!account) throw new Refusal(404, 'not_found')
    return account
  }

  private userId(): string {
    if (!peekVault()) throw new Refusal(401, 'unauthorized')
    return getVault().userId
  }

  private lookup({ id, username, vault }: Account): Api.UserLookup {
    return { id, username, public_key: toBase64Url(vault.accountPublicKey) }
  }

  private toShare({ request, createdAt }: StoredShare): Api.Share {
    const { id, type, items, recipient_id, expires_at, password } = request
    const ids = new Set(items.map(({ node_id }) => node_id))
    const roots = Array.from(ids).filter((node) => !ids.has(this.files.nodes.get(node)?.parent_id ?? ''))
    const recipient = recipient_id === undefined ? null : { id: recipient_id, username: this.account(recipient_id).username }
    return {
      id,
      node_ids: roots,
      item_count: ids.size,
      type,
      recipient,
      created_at: createdAt,
      expires_at: expires_at ?? null,
      ...(password && { has_password: true }),
      ...(request.owner_envelope && { updates: true }),
    }
  }

  private isTrashed(node: Api.Node): boolean {
    if (node.trashed_at !== null) return true
    const parent = node.parent_id === null ? undefined : this.files.nodes.get(node.parent_id)
    return parent ? this.isTrashed(parent) : false
  }

  private received({ request, ownerId, createdAt }: StoredShare): Api.IncomingShare | null {
    if (request.expires_at !== undefined && request.expires_at <= Date.now()) return null
    const ids = new Set(request.items.map(({ node_id }) => node_id))
    const items = request.items.flatMap(({ node_id, key_envelope }): Api.SharedItem[] => {
      const node = this.files.nodes.get(node_id)
      if (!node || this.isTrashed(node)) return []
      const parent_id = node.parent_id !== null && ids.has(node.parent_id) ? node.parent_id : null
      return [{ node_id, parent_id, kind: node.kind, key_envelope, meta_envelope: node.meta_envelope, content: node.content }]
    })
    if (items.length === 0) return null
    return {
      id: request.id,
      owner: this.lookup(this.account(ownerId)),
      envelope: request.envelope,
      items,
      file_count: items.filter(({ kind }) => kind === 'file').length,
      created_at: createdAt,
      expires_at: request.expires_at ?? null,
    }
  }

  private chunk(share: StoredShare | undefined, nodeId: string, index: number, contentId: string | null, missing: Refusal) {
    const received = share && this.received(share)
    if (!received) throw missing
    const item = received.items.find(({ node_id }) => node_id === nodeId)
    const record = contentId !== null && item?.content?.id === contentId ? this.files.chunks.get(contentId)?.get(index) : undefined
    if (!record) throw new Refusal(404, 'not_found')
    return record
  }

  private route(method: string, path: string, query: URLSearchParams, body: unknown): unknown {
    const [, area, id = '', action, nodeId = '', , index] = path.split('/')
    if (area === 'public') {
      const [, , , shareId = '', kind, sharedId = '', , chunkIndex] = path.split('/')
      const share = this.shares.get(shareId)
      const gone = new Refusal(410, 'gone')
      const usable = this.settings.public_links_enabled && share?.request.type === 'link' ? share : undefined
      const password = usable?.request.password
      if (kind === 'unlock') {
        if (!password) throw gone
        if ((body as { proof: string }).proof !== password.proof) throw new Refusal(403, 'forbidden')
        return { access: this.linkAccess }
      }
      if (password && new Headers(JSON.parse(this.requests.at(-1)?.headers ?? '[]') as [string, string][]).get('X-Link-Access') !== this.linkAccess) {
        if (kind === 'nodes') throw new Refusal(401, 'unauthorized')
        return { id: shareId, kdf: password.kdf } satisfies Api.LockedShare
      }
      if (kind === 'nodes') return this.chunk(usable, sharedId, Number(chunkIndex), query.get('content'), gone)
      const received = usable && this.received(usable)
      if (!received) throw gone
      const { envelope, items, expires_at } = received
      return { id: shareId, envelope, items, expires_at } satisfies Api.PublicShare
    }
    if (area === 'status') return { initialized: true, registration_open: false, version: 'test' }
    const userId = this.userId()
    if (area === 'nodes' && query.has('parent')) return { nodes: this.files.children(query.get('parent') === 'root' ? null : query.get('parent')) }
    if (area === 'nodes' && this.files.nodes.has(id)) return this.files.nodes.get(id)
    if (area === 'nodes') return { nodes: Array.from(this.files.nodes.values()).filter((node) => node.trashed_at === null) }
    if (area === 'users') {
      const account = this.accounts.find(({ username }) => username === query.get('username'))
      if (!account) throw new Refusal(404, 'not_found')
      return this.lookup(account)
    }
    if (area === 'shares') {
      if (action === 'nodes') return this.chunk(this.shares.get(id), nodeId, Number(index), query.get('content'), new Refusal(404, 'not_found'))
      if (id === 'incomplete') return { shares: this.incomplete(userId) } satisfies Api.IncompleteSharesResponse
      if (action === 'items' || action === 'updates') {
        const share = this.shares.get(id)
        if (share?.ownerId !== userId || !share.request.owner_envelope) throw new Refusal(404, 'not_found')
        if (action === 'items') return { added: this.addItems(share, (body as { items: Api.SharedKey[] }).items) }
        delete share.request.owner_envelope
        return undefined
      }
      return this.routeShares(method, id, userId, body)
    }
    if (area === 'tokens') return this.routeTokens(method, id, body)
    if (area === 'admin') return this.routeAdmin(method, id, action ?? '', nodeId, query, body)
    return {}
  }

  private incomplete(userId: string): Api.IncompleteShare[] {
    return Array.from(this.shares.values()).flatMap(({ ownerId, request }) => {
      if (ownerId !== userId || !request.owner_envelope) return []
      const { id, type, items, owner_envelope } = request
      const ids = new Set(items.map(({ node_id }) => node_id))
      const depthOf = (node: Api.Node): number => {
        const parent = this.files.nodes.get(node.parent_id ?? '')
        return !parent ? NaN : ids.has(parent.id) ? 1 : depthOf(parent) + 1
      }
      const missing = Array.from(this.files.nodes.values())
        .filter((node) => !ids.has(node.id) && !this.isTrashed(node) && !Number.isNaN(depthOf(node)))
        .sort((a, b) => depthOf(a) - depthOf(b))
      const fitting = missing.slice(0, Math.max(0, this.maxShareItems - items.length))
      return {
        id,
        type,
        recipient: request.recipient_id === undefined ? null : { id: request.recipient_id, username: this.account(request.recipient_id).username },
        owner_envelope,
        missing: missing.length,
        items: fitting.map(({ id: node_id, key_envelope }) => ({ node_id, key_envelope })),
      }
    })
  }

  private addItems({ request }: StoredShare, items: Api.SharedKey[]): number {
    const before = request.items.length
    for (const item of items) {
      const parent = this.files.nodes.get(item.node_id)?.parent_id
      if (request.items.length < this.maxShareItems && request.items.some(({ node_id }) => node_id === parent)) request.items.push(item)
    }
    return request.items.length - before
  }

  private routeShares(method: string, id: string, userId: string, body: unknown): unknown {
    const all = Array.from(this.shares.values())
    if (method === 'GET' && id === 'incoming') {
      const own = all.filter(({ request }) => request.recipient_id === userId)
      const shares = own.flatMap((share) => this.received(share) ?? [])
      return { shares: shares.map((share) => ({ ...share, items: share.items.filter(({ parent_id }) => parent_id === null) })) }
    }
    if (method === 'GET' && id !== '') {
      const share = this.shares.get(id)
      const received = share?.request.recipient_id === userId ? this.received(share) : null
      if (!received) throw new Refusal(404, 'not_found')
      return received
    }
    if (method === 'GET') {
      const { public_links_enabled: enabled, max_link_ttl_days: max_ttl_days } = this.settings
      return {
        shares: all.filter(({ ownerId }) => ownerId === userId).map((share) => this.toShare(share)),
        link_policy: { enabled, max_ttl_days },
      }
    }
    if (method === 'DELETE') {
      const share = this.shares.get(id)
      if (share?.ownerId !== userId && share?.request.recipient_id !== userId) throw new Refusal(404, 'not_found')
      this.shares.delete(id)
      return undefined
    }
    const request = body as Api.CreateShareRequest
    fromBase64Url(request.envelope)
    if (request.type === 'link') {
      const { public_links_enabled: enabled, max_link_ttl_days: days } = this.settings
      if (!enabled) throw new Refusal(403, 'forbidden')
      if (days > 0 && (request.expires_at ?? Infinity) > Date.now() + days * 86_400_000 + 60_000) throw new Refusal(400, 'bad_request')
    }
    const share = { ownerId: userId, request, createdAt: Date.now() }
    this.shares.set(request.id, share)
    return this.toShare(share)
  }

  private routeTokens(method: string, id: string, body: unknown): unknown {
    if (method === 'GET') return { external_api_enabled: this.settings.external_api_enabled, tokens: this.tokens }
    if (method === 'DELETE') {
      this.tokens = this.tokens.filter((token) => token.id !== id)
      return undefined
    }
    const { name, scopes, expires_at } = body as Api.CreateTokenRequest
    const { userId } = getVault()
    const token: Api.Token = {
      id: newId(),
      name,
      scopes,
      created_at: Date.now(),
      expires_at: expires_at ?? null,
      last_used_at: null,
      device_id: null,
      user: { id: userId, username: this.account(userId).username },
    }
    this.tokens = [token, ...this.tokens]
    return { token, secret: `pvl_${token.id}_secret_part` } satisfies Api.CreatedToken
  }

  private routeAdmin(method: string, area: string, id: string, detail: string, query: URLSearchParams, body: unknown): unknown {
    switch (`${method} ${area}`) {
      case 'GET status':
        return {
          version: '1.2.3',
          go_version: 'go1.27',
          uptime_seconds: 90_000,
          schema_version: 4,
          users: this.users.length,
          nodes: 12,
          stored_bytes: 2048,
          scheduled_deletions: this.users.filter(({ deletion }) => deletion).length,
          disk_free_bytes: 50,
          disk_total_bytes: 100,
          tls_not_after: null,
        } satisfies Api.AdminStatus
      case 'POST users': {
        const { username } = body as Api.ScheduleDeletionRequest
        const now = Date.now()
        const deletion = { scheduled_by: 'ada', scheduled_at: now, due_at: now + 14 * 86_400_000 }
        this.users = this.users.map((user) => (user.id === id && user.username === username ? { ...user, deletion } : user))
        return undefined
      }
      case 'DELETE users':
        this.users = this.users.map((user) => (user.id === id ? { ...user, deletion: null } : user))
        return undefined
      case 'GET users':
        if (detail === 'deletion') return { files: 12, folders: 3, vaults: 1, used_bytes: 1024 } satisfies Api.AccountLoss
        return id
          ? { days: [{ day: new Date().toISOString().slice(0, 10), requests: 7, denied: 3 }] satisfies Api.UsageDay[] }
          : { users: this.users }
      case 'PATCH users': {
        const changed = this.users.map((user) => (user.id === id ? { ...user, ...(body as Partial<Api.AdminUser>) } : user))
        if (!changed.some(({ role, disabled }) => role === 'admin' && !disabled)) throw new Refusal(409, 'conflict')
        this.users = changed
        return this.users.find((user) => user.id === id)
      }
      case 'GET invites':
        return { invites: this.invites }
      case 'POST invites': {
        const { expires_at = null } = body as { expires_at?: number }
        const invite = { id: newId(), created_by: 'ada', created_at: Date.now(), expires_at, used_by: null }
        this.invites = [invite, ...this.invites]
        return { id: invite.id, code: 'INVITECODE', expires_at } satisfies Api.CreatedInvite
      }
      case 'DELETE invites':
        this.invites = this.invites.filter((invite) => invite.id !== id)
        return undefined
      case 'GET settings':
        return this.settings
      case 'PATCH settings':
        this.settings = { ...this.settings, ...(body as Partial<Api.ServerSettings>) }
        return this.settings
      case 'GET tokens':
        return { tokens: this.tokens }
      case 'DELETE tokens':
        this.tokens = this.tokens.filter((token) => token.id !== id)
        return undefined
      case 'GET api-usage':
        return {
          days: [{ day: '2026-12-27', requests: 5, denied: 2 }],
          recent: [{ at: Date.now(), token_id: null, username: null, method: 'GET', route: '/me', status: 401, ip: '192.0.2.7' }],
        } satisfies Api.ApiUsage
      case 'GET events': {
        const before = Number(query.get('before') ?? Infinity)
        return { events: this.events.filter((event) => Number(event.id) < before).slice(0, 2) }
      }
      case 'GET backups':
        return { backups: this.backups }
      case 'POST backups':
        this.backups = [{ name: 'pavilion-manual.db', size: 4096, created_at: Date.now() }, ...this.backups]
        return { backups: this.backups }
    }
    throw new Refusal(404, 'not_found')
  }
}
