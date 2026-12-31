import { vi } from 'vitest'
import { SessionController } from '@/app/sessionController'
import type * as Api from '@/services/api/types'
import { fromBase64Url, newId, sha256, toBase64Url } from '@/services/crypto'
import { concat } from '@/services/crypto/bytes'
import { FakeIndexedDb, FakeKeyRange } from '@/services/crypto/testing/fakeIndexedDb'
import { setVault } from '@/services/vault/session'

/** The only code that this server accepts from an authenticator app. */
export const TOTP_CODE = '123456'

interface StoredDevice extends Omit<Api.Device, 'current'> {
  userId: string
  envelope: string
}

interface StoredUser {
  user: Api.SessionUser
  register: Api.RegisterRequest
  version: number
  hasTotp: boolean
}

interface StoredSession {
  id: string
  userId: string
  deviceId: string | null
  csrf: string
}

/** One browser profile: its cookies and its IndexedDB. */
class Browser {
  sessionId: string | null = null
  readonly devices = new Map<string, string>()
  readonly database = new FakeIndexedDb()
}

class Failure extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string) {
    super(code)
    this.status = status
    this.code = code
  }
}

/** Follows the API contract closely enough to run the client flows with real cryptography. */
export class FakeServer {
  readonly users = new Map<string, StoredUser>()
  readonly devices = new Map<string, StoredDevice>()
  readonly sessions = new Map<string, StoredSession>()
  readonly nodes = new Map<string, Api.NodeKeyEnvelope>()
  readonly safes = new Map<string, Api.SafeHeaderEnvelope>()
  /** Keys of shares that take new files. */
  readonly shareKeys = new Map<string, Api.NodeKeyEnvelope>()
  readonly requests: { method: string; path: string; body: unknown; headers: Headers }[] = []
  status: Api.ServerStatus = { initialized: false, registration_open: true, version: 'test' }
  /** Codes for one account each, used while registration is closed. */
  readonly invites = new Set<string>()
  /** Applies the next matching request, then loses the answer. */
  loseAnswerTo: string | null = null
  /** Runs once before the next matching request. */
  before: { path: string; run: () => void } | null = null
  private browser = new Browser()
  private readonly recoveryTokens = new Map<string, string>()

  install() {
    vi.stubGlobal('fetch', async (input: string, init: RequestInit) => this.fetch(input, init))
    vi.stubGlobal('IDBKeyRange', FakeKeyRange)
    vi.stubGlobal('indexedDB', this.browser.database)
    return this
  }

  newBrowser() {
    return new Browser()
  }

  currentBrowser() {
    return this.browser
  }

  /** Behaves like opening Pavilion in this browser: memory is empty, cookies and IndexedDB are kept. */
  async open(browser = this.browser): Promise<SessionController> {
    this.browser = browser
    vi.stubGlobal('indexedDB', browser.database)
    setVault(null)
    const controller = new SessionController()
    await controller.refresh()
    return controller
  }

  sent(path: string): unknown {
    return this.requests.findLast((request) => request.path === path)?.body
  }

  private async fetch(input: string, init: RequestInit): Promise<Response> {
    const method = init.method ?? 'GET'
    const path = input.replace('/api/v1', '')
    const body = typeof init.body === 'string' ? (JSON.parse(init.body) as unknown) : init.body
    this.requests.push({ method, path, body, headers: new Headers(init.headers) })
    if (this.before?.path === path) {
      const { run } = this.before
      this.before = null
      run()
    }
    try {
      const result = await this.handle(method, path, body, new Headers(init.headers))
      if (this.loseAnswerTo === path) {
        this.loseAnswerTo = null
        throw new TypeError('Failed to fetch')
      }
      return result === undefined ? new Response(null, { status: 204 }) : Response.json(result)
    } catch (error) {
      if (!(error instanceof Failure)) throw error
      return Response.json({ error: { code: error.code, message: error.code } }, { status: error.status })
    }
  }

  private session(): StoredSession {
    const session = this.sessions.get(this.browser.sessionId ?? '')
    if (!session) throw new Failure(401, 'unauthorized')
    return session
  }

  private account(id: string): StoredUser {
    const account = this.users.get(id)
    if (!account) throw new Failure(404, 'not_found')
    return account
  }

  private registered(): { account: StoredUser; device: StoredDevice } {
    const session = this.session()
    const device = this.devices.get(session.deviceId ?? '')
    if (!device) throw new Failure(403, 'device_required')
    return { account: this.account(session.userId), device }
  }

  private toDevice({ id, name, kind, public_key, created_at, last_seen_at, last_ip }: StoredDevice): Api.Device {
    const current = id === this.session().deviceId
    return { id, name, kind, public_key, created_at, last_seen_at, last_ip, current }
  }

  private async toSession(passwordProven = false): Promise<Api.Session> {
    const session = this.session()
    const { user, register, version } = this.account(session.userId)
    const device = this.devices.get(session.deviceId ?? '')
    const envelope = fromBase64Url(register.vault_password_envelope)
    const answer = {
      user,
      csrf_token: session.csrf,
      account_public_key: register.account_public_key,
      device: device ? this.toDevice(device) : null,
    }
    if (!device && !passwordProven) return { ...answer, vault: null }
    const vault = {
      version,
      kdf: register.kdf,
      password_envelope: passwordProven ? register.vault_password_envelope : '',
      device_envelope: device?.envelope ?? '',
      account_private_envelope: register.account_private_envelope,
    }
    const password_check = toBase64Url(concat(envelope.subarray(0, 14), await sha256(envelope)))
    return { ...answer, vault: { ...vault, password_check } }
  }

  private signIn(userId: string, passwordProven = false): Promise<Api.Session> {
    const deviceId = this.browser.devices.get(userId)
    const id = newId()
    const known = deviceId !== undefined && this.devices.has(deviceId)
    this.sessions.set(id, { id, userId, deviceId: known ? deviceId : null, csrf: `csrf-${id}` })
    this.browser.sessionId = id
    return this.toSession(passwordProven)
  }

  private addDevice(userId: string, device: Api.NewDevice) {
    const now = Date.now()
    this.devices.set(device.id, {
      ...device,
      userId,
      kind: 'web',
      created_at: now,
      last_seen_at: now,
      last_ip: '192.0.2.1',
    })
    this.browser.devices.set(userId, device.id)
  }

  private byName(username: string) {
    return Array.from(this.users.values()).find(({ user }) => user.username === username)
  }

  private handle(method: string, path: string, body: unknown, headers: Headers): unknown {
    const isPublic = path.startsWith('/auth/') && path !== '/auth/logout'
    if (method !== 'GET' && !isPublic && headers.get('X-CSRF-Token') !== this.session().csrf) {
      throw new Failure(403, 'csrf')
    }
    const route = `${method} ${path.replace(/[0-9a-f]{32}/, '{id}')}`
    const id = /[0-9a-f]{32}/.exec(path)?.[0] ?? ''
    switch (route) {
      case 'GET /status':
        return this.status
      case 'GET /session':
        return this.toSession()
      case 'POST /auth/prelogin': {
        const { username } = body as { username: string }
        const fake: Api.Kdf = { alg: 'argon2id', m: 65536, t: 3, p: 1, salt: toBase64Url(new Uint8Array(16)) }
        return { kdf: this.byName(username)?.register.kdf ?? fake }
      }
      case 'POST /auth/register':
        return this.register(body as Api.RegisterRequest)
      case 'POST /auth/login': {
        const { username, auth_key, totp_code } = body as Api.LoginRequest
        const account = this.byName(username)
        if (account?.register.auth_key !== auth_key) throw new Failure(401, 'unauthorized')
        if (account.hasTotp && !totp_code) throw new Failure(403, 'totp_required')
        if (account.hasTotp && totp_code !== TOTP_CODE) throw new Failure(403, 'totp_invalid')
        return this.signIn(account.user.id, true)
      }
      case 'POST /auth/logout':
        this.sessions.delete(this.session().id)
        return undefined
      case 'POST /auth/recovery/start': {
        const { username, recovery_auth } = body as { username: string; recovery_auth: string }
        const account = this.byName(username)
        if (account?.register.recovery_auth !== recovery_auth) throw new Failure(401, 'unauthorized')
        const token = newId()
        this.recoveryTokens.set(token, account.user.id)
        return {
          recovery_token: token,
          user_id: account.user.id,
          vault_version: account.version,
          vault_recovery_envelope: account.register.vault_recovery_envelope,
          account_public_key: account.register.account_public_key,
          account_private_envelope: account.register.account_private_envelope,
        } satisfies Api.RecoveryStartResponse
      }
      case 'POST /auth/recovery/finish': {
        const { recovery_token, vault_version, device, ...fields } = body as Api.RecoveryFinishRequest
        const userId = this.recoveryTokens.get(recovery_token)
        if (!userId) throw new Failure(401, 'unauthorized')
        const account = this.account(userId)
        this.checkVersion(account, vault_version)
        this.recoveryTokens.delete(recovery_token)
        Object.assign(account.register, fields)
        account.hasTotp = false
        this.removeWhere(this.devices, (entry) => entry.userId === userId)
        this.removeWhere(this.sessions, (entry) => entry.userId === userId)
        this.addDevice(userId, device)
        return this.signIn(userId)
      }
      case 'GET /devices': {
        const { userId } = this.session()
        const own = Array.from(this.devices.values()).filter((device) => device.userId === userId)
        return { devices: own.map((device) => this.toDevice(device)) }
      }
      case 'POST /devices': {
        const session = this.session()
        const account = this.account(session.userId)
        const { current_auth_key, vault_version, device } = body as Api.AddDeviceRequest
        this.checkPassword(account, current_auth_key)
        this.checkVersion(account, vault_version)
        this.devices.delete(session.deviceId ?? '')
        this.addDevice(session.userId, device)
        session.deviceId = device.id
        return this.toSession()
      }
      case 'DELETE /devices/{id}':
        this.registered()
        this.devices.delete(id)
        this.removeWhere(this.sessions, ({ deviceId }) => deviceId === id)
        return undefined
      case 'POST /vault/unlock':
        this.checkPassword(
          this.account(this.session().userId),
          (body as { current_auth_key: string }).current_auth_key,
        )
        return this.toSession(true)
      case 'GET /account/totp':
        return { enabled: this.account(this.session().userId).hasTotp }
      case 'POST /account/totp/enable': {
        const { account } = this.registered()
        const { current_auth_key, code } = body as Api.EnableTotpRequest
        this.checkPassword(account, current_auth_key)
        if (account.hasTotp) throw new Failure(409, 'conflict')
        if (code !== TOTP_CODE) throw new Failure(403, 'totp_invalid')
        account.hasTotp = true
        return undefined
      }
      case 'POST /account/totp/disable': {
        const { account } = this.registered()
        this.checkPassword(account, (body as { current_auth_key: string }).current_auth_key)
        if (!account.hasTotp) throw new Failure(409, 'conflict')
        account.hasTotp = false
        return undefined
      }
      case 'POST /account/password': {
        const { account } = this.registered()
        const { current_auth_key, vault_version, ...fields } = body as Api.ChangePasswordRequest
        this.checkPassword(account, current_auth_key)
        this.checkVersion(account, vault_version)
        Object.assign(account.register, fields)
        return undefined
      }
      case 'POST /account/recovery': {
        const { account } = this.registered()
        const { current_auth_key, vault_version, ...fields } = body as Api.ReplaceRecoveryRequest
        this.checkPassword(account, current_auth_key)
        this.checkVersion(account, vault_version)
        Object.assign(account.register, fields)
        return undefined
      }
      case 'GET /vault/keys': {
        const { account } = this.registered()
        return {
          version: account.version,
          safes: Array.from(this.safes.values()),
          shares: Array.from(this.shareKeys.values()),
          nodes: Array.from(this.nodes.values()),
        } satisfies Api.VaultKeysResponse
      }
      case 'POST /vault/rotate':
        this.rotate(body as Api.RotateVaultRequest)
        return undefined
    }
    throw new Failure(404, 'not_found')
  }

  private removeWhere<T>(map: Map<string, T>, matches: (value: T) => boolean) {
    for (const [key, value] of map) if (matches(value)) map.delete(key)
  }

  private checkVersion(account: StoredUser, version: number) {
    if (account.version !== version) throw new Failure(409, 'conflict')
  }

  private checkPassword(account: StoredUser, authKey: string) {
    if (account.register.auth_key !== authKey) throw new Failure(403, 'forbidden')
  }

  private register(request: Api.RegisterRequest): Promise<Api.Session> {
    const existing = this.users.get(request.user_id)
    if (!existing) {
      if (this.byName(request.username)) throw new Failure(409, 'conflict')
      const isClosed = this.status.initialized && !this.status.registration_open
      if (isClosed && !this.invites.delete(request.invite ?? '')) throw new Failure(403, 'forbidden')
      const role = this.users.size === 0 ? 'admin' : 'user'
      const user = { id: request.user_id, username: request.username, role, quota_bytes: 0, used_bytes: 0, trash_days: 30, trash_never_allowed: true, deletion: null } as const
      this.users.set(user.id, { user, register: { ...request }, version: 1, hasTotp: false })
      this.status = { ...this.status, initialized: true }
      this.addDevice(user.id, request.device)
    }
    return this.signIn(request.user_id)
  }

  private rotate(request: Api.RotateVaultRequest): void {
    const { account, device } = this.registered()
    const { current_auth_key, from_version, nodes, safes, shares, device_envelope, ...fields } = request
    this.checkPassword(account, current_auth_key)
    this.checkVersion(account, from_version)
    const sameSet = nodes.length === this.nodes.size && nodes.every((node) => this.nodes.has(node.id))
    const sameSafes = safes.length === this.safes.size && safes.every((safe) => this.safes.has(safe.id))
    const sameShares = shares.length === this.shareKeys.size && shares.every((share) => this.shareKeys.has(share.id))
    if (!sameSet || !sameSafes || !sameShares) throw new Failure(409, 'conflict')
    nodes.forEach((node) => this.nodes.set(node.id, node))
    shares.forEach((share) => this.shareKeys.set(share.id, share))
    safes.forEach((safe) => this.safes.set(safe.id, safe))
    Object.assign(account.register, fields)
    account.version++
    device.envelope = device_envelope
    const { userId, id } = device
    this.removeWhere(this.devices, (other) => other.userId === userId && other.id !== id)
    this.removeWhere(this.sessions, ({ deviceId }) => deviceId !== null && !this.devices.has(deviceId))
  }
}
