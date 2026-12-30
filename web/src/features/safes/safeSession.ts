import { useCallback, useSyncExternalStore } from 'react'
import { downloadQueue } from '@/features/downloads/downloadQueue'
import { UserError } from '@/features/files/errors'
import { t } from '@/i18n'
import { api, ApiError, isOutcomeUnknown } from '@/services/api/client'
import type {
  CreateSafeRequest,
  ReplaceSafeHeaderRequest,
  Safe,
  SafesResponse,
  SafeWithIndex,
  SaveSafeIndexRequest,
} from '@/services/api/types'
import { confirmPassword, postCredentials } from '@/services/auth/credentials'
import { WrongPasswordError } from '@/services/auth/errors'
import { withKeyStore } from '@/services/auth/keyStore'
import {
  DecryptionError,
  fromBase64Url,
  generateSafeKey,
  newId,
  openSafeHeader,
  openSafeIndex,
  openSafeKey,
  safeBlockIds,
  SafeFullError,
  sealSafeHeader,
  sealSafeIndex,
  sealSafeKey,
  toBase64Url,
  type SafeHeader,
  type SafeKey,
} from '@/services/crypto'
import { getVault, onVaultChange, peekVault } from '@/services/vault/session'
import { withRetry } from '@/utils/retry'
import { decodeIndex, encodeIndex, type SafeBuild, type SafeFile, type SafeTree } from './safeIndex'

/** An index can take 16 MiB. */
const INDEX_TIMEOUT = 10 * 60_000
const SAVE_ATTEMPTS = 5

/** A vault in the list of My Files, readable without its password. */
export interface SafeSummary {
  id: string
  /** Null when the header is damaged. */
  name: string | null
}

export interface SafeList {
  status: 'loading' | 'ready' | 'error'
  safes: readonly SafeSummary[]
  /** 0 means no limit. */
  maxFileBytes: number
  error: unknown
}

export interface OpenSafe {
  id: string
  name: string
  tree: SafeTree
  /** The server returned an older index than this browser has seen before. */
  isRolledBack: boolean
}

interface PendingChange {
  build: SafeBuild
  resolve: () => void
  reject: (error: unknown) => void
}

interface State {
  view: OpenSafe
  userId: string
  key: SafeKey
  revision: number
  /** The last answer was lost, so the revision may be outdated. */
  isStale: boolean
  /** Hidden from the pages; the key stays only until running transfers have ended. */
  isClosing: boolean
  holds: number
  pending: PendingChange[]
  isSaving: boolean
}

const hasCode = (error: unknown, code: ApiError['code']) => error instanceof ApiError && error.code === code
const emptyList: SafeList = { status: 'loading', safes: [], maxFileBytes: 0, error: null }

export class SafeClosedError extends UserError {
  override name = 'SafeClosedError'

  constructor() {
    super(t('safes.closed'))
  }
}

async function blockIdsOf(files: readonly SafeFile[]): Promise<string[]> {
  const ids: string[] = []
  for (const { key, size } of files) ids.push(...(await safeBlockIds(key, size)))
  return ids
}

async function isAccountPassword(password: string): Promise<boolean> {
  try {
    await confirmPassword(password)
    return true
  } catch (error) {
    if (error instanceof WrongPasswordError) return false
    throw error
  }
}

async function assertSeparatePassword(password: string) {
  if (await isAccountPassword(password)) throw new UserError(t('safes.sameAsAccount'))
}

/** Holds the keys and trees of open vaults in memory only. */
class SafeSessions {
  private readonly states = new Map<string, State>()
  private readonly listeners = new Set<() => void>()
  private readonly closeListeners = new Set<(safeId: string) => void>()
  private list = emptyList
  private requested = 0
  /** The newest request for the list that was answered. */
  private answered = 0
  private userId: string | null = null

  constructor() {
    onVaultChange(() => {
      const userId = peekVault()?.userId ?? null
      if (userId === this.userId) return
      this.userId = userId
      for (const id of Array.from(this.states.keys())) this.wipe(id)
      this.list = emptyList
      this.notify()
    })
    downloadQueue.subscribe(() => {
      for (const [id, state] of this.states) if (state.isClosing) this.wipeIfIdle(id)
    })
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  /** Runs the listener when a key is gone, for work that must not outlive it. */
  onClose(listener: (safeId: string) => void) {
    this.closeListeners.add(listener)
  }

  private notify() {
    this.listeners.forEach((listener) => listener())
  }

  getList = () => this.list

  /** Null while the vault is locked. */
  get(id: string): OpenSafe | null {
    const state = this.states.get(id)
    return state && !state.isClosing ? state.view : null
  }

  hasOpen = () => this.openIds() !== ''

  /** Joined, so that React can compare the value. */
  openIds = () => Array.from(this.states).flatMap(([id, { isClosing }]) => (isClosing ? [] : id)).join()

  isClosing = (id: string) => this.states.get(id)?.isClosing ?? false

  private state(id: string): State {
    const state = this.states.get(id)
    if (!state) throw new SafeClosedError()
    return state
  }

  async reload(): Promise<void> {
    const vault = getVault()
    this.userId = vault.userId
    const request = ++this.requested
    // An answer that was overtaken could bring a deleted vault back.
    const isOutdated = () => peekVault()?.userId !== vault.userId || request < this.answered
    if (this.list.status === 'error') {
      this.list = emptyList
      this.notify()
    }
    try {
      const { safes, max_file_bytes: maxFileBytes } = await api.get<SafesResponse>('/safes')
      const summaries = await Promise.all(safes.map(({ id, header }) => this.summarize(id, header)))
      if (isOutdated()) return
      this.answered = request
      this.list = { status: 'ready', safes: summaries, maxFileBytes, error: null }
    } catch (error) {
      if (isOutdated()) return
      if (this.list.status !== 'ready') this.list = { ...emptyList, status: 'error', error }
    }
    this.notify()
  }

  private async summarize(id: string, header: string): Promise<SafeSummary> {
    try {
      return { id, name: (await this.openHeader(id, header)).name }
    } catch {
      return { id, name: null }
    }
  }

  private openHeader(id: string, header: string, { vaultKey, userId } = getVault()): Promise<SafeHeader> {
    return openSafeHeader(vaultKey, fromBase64Url(header), { userId, safeId: id })
  }

  /** Returns the ID of the new vault, which is open already. */
  async create(name: string, password: string): Promise<string> {
    await assertSeparatePassword(password)
    const { vaultKey, userId, vaultVersion } = getVault()
    const id = newId()
    const scope = { userId, safeId: id }
    const key = generateSafeKey()
    const tree: SafeTree = new Map()
    const body: CreateSafeRequest = {
      id,
      vault_version: vaultVersion,
      header: toBase64Url(await sealSafeHeader(vaultKey, { name, ...(await sealSafeKey(password, key, scope)) }, scope)),
      index_envelope: toBase64Url(await sealSafeIndex(key, id, 1, encodeIndex(tree))),
    }
    await withRetry(() => api.post<Safe>('/safes', body), { attempts: 3 })
    this.open(userId, key, 1, { id, name, tree, isRolledBack: false })
    await this.reload()
    return id
  }

  private open(userId: string, key: SafeKey, revision: number, view: OpenSafe) {
    if (peekVault()?.userId !== userId) throw new SafeClosedError()
    // Another dialog may have been faster.
    if (this.states.has(view.id)) return
    this.userId = userId
    this.states.set(view.id, { view, userId, key, revision, isStale: false, isClosing: false, holds: 0, pending: [], isSaving: false })
    void this.pin(userId, view.id, revision)
    this.notify()
  }

  /** The browser stays usable when it cannot store anything; only old answers go unnoticed then. */
  private async pin(userId: string, id: string, revision: number | null) {
    await withKeyStore((store) => store.setSafeRevision(userId, id, revision)).catch(() => undefined)
  }

  private fetch = (id: string) => withRetry(() => api.get<SafeWithIndex>(`/safes/${id}`, { timeout: INDEX_TIMEOUT }), { attempts: 3 })

  private async unwrap(header: SafeHeader, password: string, userId: string, id: string): Promise<SafeKey> {
    try {
      return await openSafeKey(password, header, { userId, safeId: id })
    } catch (error) {
      if (error instanceof DecryptionError) throw new WrongPasswordError()
      throw error
    }
  }

  async unlock(id: string, password: string): Promise<void> {
    const { userId } = getVault()
    const safe = await this.fetch(id)
    const header = await this.openHeader(id, safe.header)
    const key = await this.unwrap(header, password, userId, id)
    const known = this.states.get(id)
    if (known) {
      // Transfers of the previous session still use the same key.
      known.isClosing = false
      this.notify()
      return
    }
    const tree = decodeIndex(await openSafeIndex(key, id, safe.revision, fromBase64Url(safe.index_envelope)))
    const pinned = await withKeyStore((store) => store.getSafeRevision(userId, id)).catch(() => 0)
    this.open(userId, key, safe.revision, { id, name: header.name, tree, isRolledBack: safe.revision < pinned })
  }

  /** Keeps the key until the returned function is called, even when the vault is locked meanwhile. */
  hold(id: string): () => void {
    const state = this.state(id)
    state.holds++
    let released = false
    return () => {
      if (released) return
      released = true
      state.holds--
      if (state.isClosing) this.wipeIfIdle(id)
    }
  }

  /** Hides the vault at once and drops its key as soon as nothing is transferred any more. */
  lock(id: string) {
    const state = this.states.get(id)
    if (!state) return
    state.isClosing = true
    this.wipeIfIdle(id)
    this.notify()
  }

  lockAll() {
    for (const id of Array.from(this.states.keys())) this.lock(id)
  }

  private wipeIfIdle(id: string) {
    const state = this.states.get(id)
    if (state && state.holds === 0 && state.pending.length === 0 && !state.isSaving && !downloadQueue.isBusyWith(id)) this.wipe(id)
  }

  private wipe(id: string) {
    const state = this.states.get(id)
    if (!state) return
    this.states.delete(id)
    state.pending.splice(0).forEach(({ reject }) => reject(new SafeClosedError()))
    this.closeListeners.forEach((listener) => listener(id))
    downloadQueue.forget(id)
    for (const { file } of state.view.tree.values()) file?.key.fill(0)
    state.key.fill(0)
    this.notify()
  }

  private async refresh(state: State): Promise<void> {
    const { id } = state.view
    let safe: SafeWithIndex
    try {
      safe = await this.fetch(id)
    } catch (error) {
      if (hasCode(error, 'not_found')) this.wipe(id)
      throw error
    }
    if (safe.revision < state.revision) throw new UserError(t('safes.rolledBack'))
    if (safe.revision > state.revision) {
      const tree = decodeIndex(await openSafeIndex(state.key, id, safe.revision, fromBase64Url(safe.index_envelope)))
      this.adopt(state, safe.revision, tree)
    }
    state.isStale = false
  }

  private adopt(state: State, revision: number, tree: SafeTree) {
    state.revision = revision
    state.view = { ...state.view, tree }
    void this.pin(state.userId, state.view.id, revision)
    this.notify()
  }

  /** Loads what other devices changed. */
  async update(id: string): Promise<void> {
    const state = this.states.get(id)
    if (!state || state.isClosing) return
    state.isStale = true
    await this.change(id, (tree) => ({ tree }))
  }

  /** Changes that arrive while the index is being saved go into one common save. */
  change(id: string, build: SafeBuild): Promise<void> {
    const state = this.state(id)
    return new Promise((resolve, reject) => {
      state.pending.push({ build, resolve, reject })
      if (!state.isSaving) void this.savePending(state)
    })
  }

  private async savePending(state: State) {
    state.isSaving = true
    while (state.pending.length > 0) {
      const batch = state.pending.splice(0)
      await this.save(state, batch).catch((error: unknown) => batch.forEach(({ reject }) => reject(error)))
    }
    state.isSaving = false
    if (state.isClosing) this.wipeIfIdle(state.view.id)
  }

  private async save(state: State, changes: readonly PendingChange[]): Promise<void> {
    const { id } = state.view
    let batch = changes
    for (let attempt = 1; ; attempt++) {
      if (state.isStale) await this.refresh(state)
      let { tree } = state.view
      const added: SafeFile[] = []
      const removed: SafeFile[] = []
      batch = batch.filter(({ build, reject }) => {
        try {
          const change = build(tree)
          tree = change.tree
          added.push(...(change.add ?? []))
          removed.push(...(change.remove ?? []))
          return true
        } catch (error) {
          reject(error)
          return false
        }
      })
      if (tree !== state.view.tree) {
        try {
          await this.put(state, tree, added, removed)
        } catch (error) {
          if (error instanceof SafeFullError) throw new UserError(t('safes.full'))
          if (!hasCode(error, 'conflict')) {
            state.isStale = isOutcomeUnknown(error)
            throw error
          }
          const { revision } = state
          await this.refresh(state)
          if (state.revision !== revision && attempt < SAVE_ATTEMPTS) continue
          // The server refused the change itself, because it lost blocks of one of the files.
          if (batch.length === 1) throw new UserError(t('safes.blocksLost'))
          for (const single of batch) await this.save(state, [single]).catch(single.reject)
          return
        }
        if (!this.states.has(id)) throw new SafeClosedError()
      }
      batch.forEach(({ resolve }) => resolve())
      return
    }
  }

  private async put(state: State, tree: SafeTree, added: readonly SafeFile[], removed: readonly SafeFile[]) {
    const { id } = state.view
    const revision = state.revision + 1
    // A file that came and went in the same save was never part of an index, but its blocks are stored.
    const gone = new Set(removed)
    const body: SaveSafeIndexRequest = {
      revision: state.revision,
      index_envelope: toBase64Url(await sealSafeIndex(state.key, id, revision, encodeIndex(tree))),
      add: await blockIdsOf(added.filter((file) => !gone.has(file))),
      remove: await blockIdsOf(removed),
    }
    // Locking overwrites the keys, so an index sealed after that would be lost for everyone.
    if (this.states.get(id) !== state) throw new SafeClosedError()
    await withRetry(() => api.put(`/safes/${id}/index`, body, { timeout: INDEX_TIMEOUT }))
    this.adopt(state, revision, tree)
  }

  private async replaceHeader(id: string, build: (header: SafeHeader) => Promise<SafeHeader>) {
    const { safes } = await withRetry(() => api.get<SafesResponse>('/safes'), { attempts: 3 })
    const previous = safes.find((safe) => safe.id === id)?.header
    if (previous === undefined) throw new UserError(t('errors.itemNotFound'))
    // One key for opening and sealing, because a rotation that finishes in between would make the vault unreadable.
    const vault = getVault()
    const { vaultKey, userId } = vault
    const header = await build(await this.openHeader(id, previous, vault))
    const body: ReplaceSafeHeaderRequest = {
      previous,
      header: toBase64Url(await sealSafeHeader(vaultKey, header, { userId, safeId: id })),
    }
    await withRetry(() => api.put(`/safes/${id}/header`, body), { attempts: 3 })
  }

  async rename(id: string, name: string): Promise<void> {
    await this.replaceHeader(id, (header) => Promise.resolve({ ...header, name }))
    const state = this.states.get(id)
    if (state) state.view = { ...state.view, name }
    await this.reload()
  }

  async changePassword(id: string, current: string, next: string): Promise<void> {
    await assertSeparatePassword(next)
    const { userId } = getVault()
    await this.replaceHeader(id, async (header) => {
      const key = await this.unwrap(header, current, userId, id)
      try {
        return { ...header, ...(await sealSafeKey(next, key, { userId, safeId: id })) }
      } finally {
        key.fill(0)
      }
    })
  }

  async delete(id: string, accountPassword: string): Promise<void> {
    const { userId } = getVault()
    const authKey = await confirmPassword(accountPassword)
    try {
      await postCredentials(`/safes/${id}/delete`, { current_auth_key: authKey }, { timeout: 15 * 60_000 })
    } catch (error) {
      if (!hasCode(error, 'not_found')) throw error
    }
    this.wipe(id)
    await this.pin(userId, id, null)
    await this.reload()
  }
}

export const safeSessions = new SafeSessions()

export const useSafeList = () => useSyncExternalStore(safeSessions.subscribe, safeSessions.getList)

/** Null while the vault is locked. */
export function useOpenSafe(id: string): OpenSafe | null {
  const read = useCallback(() => safeSessions.get(id), [id])
  return useSyncExternalStore(safeSessions.subscribe, read)
}
