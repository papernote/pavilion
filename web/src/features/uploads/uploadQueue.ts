import { describeError, UserError } from '@/features/files/errors'
import { mimeOf } from '@/features/files/fileType'
import type { FileItem, ReadableItem } from '@/features/files/item'
import { nameKey, toDisplayName, toStoredName, uniqueName } from '@/features/files/names'
import { nodeStore } from '@/features/files/nodeStore'
import { createFolder } from '@/features/files/operations'
import { t } from '@/i18n'
import { api, ApiError, isOutcomeUnknown } from '@/services/api/client'
import type { CommitUploadRequest, CreateUploadRequest, Node, Upload } from '@/services/api/types'
import {
  chunkRange,
  encryptChunk,
  encryptedSize,
  generateNodeKey,
  KeyStore,
  matchesPlaintextHash,
  newId,
  openNodeKey,
  pendingChunks,
  prepareUpload,
  resumeUpload,
  sealManifest,
  sealMetadata,
  sealPlaintextHash,
  toBase64Url,
  toHex,
  withUploadLock,
  type Bytes,
  type ContentLayout,
  type NodeMetadata,
  type PreparedUpload,
  type StagedChunk,
  type UploadState,
} from '@/services/crypto'
import { getVault, onVaultChange, peekVault, type Vault } from '@/services/vault/session'
import { forEachLimit, Semaphore } from '@/utils/pool'
import { isRetryable, withRetry } from '@/utils/retry'
import { canUploadInBackground, requestBackgroundUploads } from './backgroundUploads'
import type { Collected } from './collect'
import { fetchNode, preserve, trashCopy } from './replacedCopy'
import { deleteUploadDetails,loadUploadDetails, saveUploadDetails, type UploadDetails } from './uploadDetails'

export const uploadLimits = {
  files: 3,
  /** Chunks held in memory across all files. */
  chunks: 4,
  /** Undefined uses the protocol default. */
  chunkSize: undefined as number | undefined,
  /** Sealed copies kept on this device, and browsers stop the service worker after a few minutes. */
  background: { files: 50, bytes: 256 * 1024 * 1024 },
}

const COMMIT_ATTEMPTS = 3
const RESTARTS = 2
const EMIT_DELAY = 50
const LISTING_LIFETIME = 5000

/** The readable items of a folder by name key. */
type Listing = Map<string, ReadableItem>

export type UploadStatus =
  | 'queued'
  | 'preparing'
  | 'conflict'
  | 'uploading'
  | 'finishing'
  | 'done'
  | 'skipped'
  | 'failed'
  /** Started before the page was reloaded; the file has to be selected again. */
  | 'interrupted'

export type ConflictChoice = 'replace' | 'keep-both' | 'skip'

export interface UploadItem {
  id: string
  /** Files that were added together. */
  batch: string
  /** Null when the name of an interrupted upload is not known. */
  name: string | null
  size: number
  modified: number
  sent: number
  status: UploadStatus
  /** Waiting for a connection or for the next attempt. */
  waiting: boolean
  error: string | null
  /** The kind of the existing item with the same name. */
  conflict: FileItem['kind'] | null
  /** The previous version of the file is in the trash. */
  replaced: boolean
  /** Continues without this page. */
  background: boolean
}

type Target = { type: 'new'; parentId: string | null; metadata: NodeMetadata } | { type: 'replace'; item: ReadableItem; metadata: NodeMetadata }

interface Batch {
  id: string
  /** Stops creating folders when the session ends or nothing is left to upload. */
  controller: AbortController
  /** Files written by this batch and the job that wrote each, so that no job replaces the work of another. */
  written: Map<string, string>
  parentId: string | null
  folders: Map<string, Promise<string | null>>
  choice: ConflictChoice | null
}

interface Interrupted {
  state: UploadState
  parentId: string | null
  details: UploadDetails | null
}

interface Job {
  item: UploadItem
  file: File | null
  path: string[]
  batch: Batch
  controller: AbortController
  running: boolean
  /** Counts towards the limits for background uploads. */
  staging: boolean
  target: Target | null
  prepared: PreparedUpload | null
  interrupted: Interrupted | null
  choose: ((choice: ConflictChoice) => void) | null
  /** The server holds the upload, so it can be continued later. */
  registered: boolean
  /** The file changed after the last answer, so an answer for the whole batch does not count. */
  mustAsk: boolean
  /** The answer to the commit was lost, so the file may already be stored. */
  unconfirmed: boolean
}

/** The server no longer accepts this content ID, so the file starts over with a new one. */
class StaleUploadError extends Error {
  override name = 'StaleUploadError'
}

const hasCode = (error: unknown, code: ApiError['code']) => error instanceof ApiError && error.code === code
/** Says nothing about the upload itself, which can continue after a pause or a new sign-in. */
const isTemporary = (error: unknown) =>
  isRetryable(error) || hasCode(error, 'unauthorized') || hasCode(error, 'device_required') || hasCode(error, 'csrf')
const ended = (status: UploadStatus) => status === 'done' || status === 'skipped' || status === 'failed' || status === 'interrupted'

const describeFile = (file: File): NodeMetadata => ({
  name: toStoredName(file.name),
  mime: mimeOf(file),
  size: file.size,
  modified: file.lastModified,
})

const newBatch = (parentId: string | null): Batch => ({
  id: newId(),
  controller: new AbortController(),
  written: new Map(),
  parentId,
  folders: new Map(),
  choice: null,
})

async function readChunk(file: File, layout: ContentLayout, index: number): Promise<Bytes> {
  const { start, end } = chunkRange(layout, index)
  const plaintext: Bytes = new Uint8Array(await file.slice(start, end).arrayBuffer())
  if (plaintext.length !== end - start) throw new UserError(t('transfers.changedDuringUpload'))
  return plaintext
}

async function sealChunk(file: File, { layout, nodeKey, contentKey }: PreparedUpload, index: number): Promise<StagedChunk> {
  const plaintext = await readChunk(file, layout, index)
  const { record, hash } = await encryptChunk(contentKey, layout, index, plaintext)
  return { record, hash, plaintextHash: await sealPlaintextHash(nodeKey, layout.contentId, index, plaintext) }
}

/** The base is the version to replace, or null for a new file. */
async function sealCommit(
  { state, layout, nodeKey, contentKey }: PreparedUpload,
  hashes: ReadonlyMap<number, Bytes>,
  metadata: NodeMetadata,
  base: ReadableItem | null,
): Promise<CommitUploadRequest> {
  const ordered = Array.from({ length: layout.chunkCount }, (_, index) => hashes.get(index)).filter((hash) => hash !== undefined)
  const { envelope, root } = await sealManifest(contentKey, layout, ordered)
  return {
    records_root: toBase64Url(root),
    manifest_envelope: toBase64Url(envelope),
    content_key_envelope: toBase64Url(state.contentKeyEnvelope),
    meta_envelope: toBase64Url(await sealMetadata(nodeKey, metadata, state.nodeId)),
    ...(base
      ? { revision: base.node.revision }
      : { key_envelope: toBase64Url(state.nodeKeyEnvelope), vault_version: state.vaultVersion }),
  }
}

export class UploadQueue {
  private jobs: Job[] = []
  private snapshot: readonly UploadItem[] = []
  private readonly listeners = new Set<() => void>()
  private emitTimer: ReturnType<typeof setTimeout> | null = null
  private readonly chunkSlots = new Semaphore(uploadLimits.chunks)
  /** Names of running uploads per folder, which the server does not list yet. */
  private readonly reserved = new Map<string | null, Map<string, string>>()
  /** Shared by files that go to the same folder, because a request per file would get slower with every file. */
  private readonly listings = new Map<string | null, { time: number; items: Promise<Listing> }>()
  private store: Promise<KeyStore> | null = null
  private userId: string | null = null
  /** Batches whose empty folders are still being created. */
  private readonly adding = new Set<Batch>()
  /** Files per user that were waiting when the session ended. */
  private readonly lost = new Map<string, number>()
  private restoring: Promise<number> | null = null

  constructor() {
    onVaultChange(() => {
      const userId = peekVault()?.userId ?? null
      if (userId !== this.userId) this.reset(userId)
    })
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  getSnapshot = () => this.snapshot

  private emit() {
    this.emitTimer ??= setTimeout(() => {
      this.emitTimer = null
      this.snapshot = this.jobs.map((job) => job.item)
      this.listeners.forEach((listener) => listener())
    }, EMIT_DELAY)
  }

  private update(job: Job, change: Partial<UploadItem>) {
    job.item = { ...job.item, ...change }
    this.emit()
  }

  private keyStore(): Promise<KeyStore> {
    this.store ??= KeyStore.open().catch((error: unknown) => {
      this.store = null
      throw error
    })
    return this.store
  }

  /** Stops everything without discarding uploads, which can be resumed after the next sign-in. */
  private reset(userId: string | null) {
    const waiting = this.jobs.filter(
      ({ item, file, registered }) => file && !registered && item.status !== 'done' && item.status !== 'skipped',
    ).length
    if (this.userId && waiting > 0) this.lost.set(this.userId, (this.lost.get(this.userId) ?? 0) + waiting)
    this.userId = userId
    this.adding.forEach((batch) => batch.controller.abort())
    this.jobs.forEach((job) => {
      job.batch.controller.abort()
      job.controller.abort()
    })
    this.jobs = []
    this.reserved.clear()
    this.listings.clear()
    this.restoring = null
    this.emit()
  }

  /** Tells once how many files of this user were dropped because the session ended. */
  takeLost(userId: string): number {
    const count = this.lost.get(userId) ?? 0
    this.lost.delete(userId)
    return count
  }

  private createJob(file: File | null, path: string[], batch: Batch, item: Partial<UploadItem>): Job {
    return {
      item: {
        id: newId(),
        batch: batch.id,
        replaced: false,
        background: false,
        name: file && toDisplayName(toStoredName(file.name)),
        size: file?.size ?? 0,
        modified: file?.lastModified ?? 0,
        sent: 0,
        status: 'queued',
        waiting: false,
        error: null,
        conflict: null,
        ...item,
      },
      file,
      path,
      batch,
      controller: new AbortController(),
      running: false,
      staging: false,
      target: null,
      prepared: null,
      interrupted: null,
      choose: null,
      registered: false,
      mustAsk: false,
      unconfirmed: false,
    }
  }

  /** Rejects only when an empty folder could not be created. */
  async add(collected: Collected, parentId: string | null): Promise<void> {
    this.userId = getVault().userId
    const batch = newBatch(parentId)
    this.listings.clear()
    this.jobs.push(...collected.files.map(({ file, path }) => this.createJob(file, path, batch, {})))
    this.emit()
    this.pump()
    this.adding.add(batch)
    try {
      for (const path of collected.folders) await this.ensureFolder(batch, path)
    } catch (error) {
      if (!batch.controller.signal.aborted) throw error
    } finally {
      this.adding.delete(batch)
    }
  }

  private pump() {
    // Files that continue without the page make room, so that as many as possible get that far.
    let running = this.jobs.filter((job) => job.running && !job.item.background).length
    for (const job of this.jobs) {
      if (running >= uploadLimits.files) return
      if (job.item.status !== 'queued' || job.running) continue
      running++
      void this.run(job)
    }
  }

  private async run(job: Job): Promise<void> {
    job.running = true
    const { signal } = job.controller
    try {
      this.update(job, { status: 'preparing', error: null })
      await this.restoring
      for (let restarts = 0; ; restarts++) {
        try {
          await this.upload(job, signal)
          break
        } catch (error) {
          if (!(error instanceof StaleUploadError) || restarts >= RESTARTS) throw error
          await this.discard(job)
          this.release(job)
          this.listings.clear()
        }
      }
    } catch (error) {
      if (!signal.aborted) {
        this.update(job, { status: 'failed', waiting: false, error: job.unconfirmed ? t('transfers.unconfirmed') : this.describe(error) })
        // The copy of the old version would otherwise stay visible until the next attempt.
        const state = job.unconfirmed ? undefined : job.prepared?.state
        if (state?.replaced) await this.keyStore().then((store) => trashCopy(store, state)).catch(() => undefined)
      }
    } finally {
      job.running = false
      job.staging = false
      if (job.item.background) this.update(job, { background: false })
      this.release(job)
      this.pump()
    }
  }

  private describe(error: unknown): string {
    if (error instanceof StaleUploadError) return t('transfers.notAccepted')
    if (error instanceof DOMException && error.name === 'NotReadableError') {
      return t('transfers.notReadable')
    }
    return describeError(error)
  }

  /** Finds or creates the folder; files of one batch share the work. */
  private ensureFolder(batch: Batch, path: string[]): Promise<string | null> {
    const name = path.at(-1)
    if (name === undefined) return Promise.resolve(batch.parentId)
    // The separator cannot be part of a stored name.
    const key = path.map(nameKey).join('/')
    const known = batch.folders.get(key)
    if (known) return known
    const { signal } = batch.controller
    const folder = this.ensureFolder(batch, path.slice(0, -1)).then(async (parentId) => {
      const siblings = await withRetry(() => nodeStore.fetchChildren(parentId, signal), { signal })
      const same = siblings.filter((item) => item.readable && nameKey(item.meta.name) === nameKey(name))
      const existing = same.find((item) => item.kind === 'folder')
      if (existing) return existing.id
      const taken = new Set(siblings.flatMap((item) => (item.readable ? [nameKey(item.meta.name)] : [])))
      const created = await createFolder(parentId, uniqueName(name, taken), signal)
      await this.addToListing(created)
      return created.id
    })
    batch.folders.set(key, folder)
    folder.catch(() => batch.folders.delete(key))
    return folder
  }

  private list(parentId: string | null): Promise<Listing> {
    const known = this.listings.get(parentId)
    if (known && Date.now() - known.time < LISTING_LIFETIME) return known.items
    const items = withRetry(() => nodeStore.fetchChildren(parentId)).then((children) => {
      const listing: Listing = new Map()
      for (const item of children) {
        if (item.readable && !listing.has(nameKey(item.meta.name))) listing.set(nameKey(item.meta.name), item)
      }
      return listing
    })
    const entry = { time: Date.now(), items }
    this.listings.set(parentId, entry)
    items.catch(() => {
      if (this.listings.get(parentId) === entry) this.listings.delete(parentId)
    })
    return items
  }

  private async addToListing(item: FileItem | undefined) {
    if (!item?.readable) return
    const listing = await this.listings.get(item.parentId)?.items.catch(() => null)
    listing?.set(nameKey(item.meta.name), item)
  }

  private reserve(job: Job, parentId: string | null, name: string) {
    const names = this.reserved.get(parentId) ?? new Map<string, string>()
    names.set(nameKey(name), job.item.id)
    this.reserved.set(parentId, names)
  }

  private release(job: Job) {
    for (const [parentId, names] of this.reserved) {
      names.forEach((id, name) => {
        if (id === job.item.id) names.delete(name)
      })
      if (names.size === 0) this.reserved.delete(parentId)
    }
  }

  private async askAboutConflict(job: Job, kind: FileItem['kind'], signal: AbortSignal): Promise<ConflictChoice> {
    const { batch } = job
    if (batch.choice && !job.mustAsk && !(batch.choice === 'replace' && kind === 'folder')) return batch.choice
    this.update(job, { status: 'conflict', conflict: kind })
    try {
      const choice = await new Promise<ConflictChoice>((resolve, reject) => {
        job.choose = resolve
        signal.addEventListener('abort', () => reject(signal.reason as Error), { once: true })
      })
      job.mustAsk = false
      return choice
    } finally {
      job.choose = null
      if (!signal.aborted) this.update(job, { status: 'preparing', conflict: null })
    }
  }

  resolveConflict(id: string, choice: ConflictChoice, forAll: boolean) {
    const job = this.jobs.find((entry) => entry.item.id === id)
    if (!job) return
    if (!forAll) {
      job.choose?.(choice)
      return
    }
    job.batch.choice = choice
    for (const other of this.jobs) {
      const possible = other === job || (!other.mustAsk && (choice !== 'replace' || other.item.conflict === 'file'))
      if (other.batch === job.batch && possible) other.choose?.(choice)
    }
  }

  /** Returns null when the user skips the file. */
  private async chooseTarget(job: Job, file: File, signal: AbortSignal): Promise<Target | null> {
    const parentId = await this.ensureFolder(job.batch, job.path)
    let siblings = await this.list(parentId)
    signal.throwIfAborted()
    const metadata = describeFile(file)
    const existing = siblings.get(nameKey(metadata.name))
    const { written } = job.batch
    const isFromBatch = (id: string) => (written.get(id) ?? job.item.id) !== job.item.id
    if (existing && !isFromBatch(existing.id)) {
      const choice = await this.askAboutConflict(job, existing.kind, signal)
      if (choice === 'skip') return null
      // One answer for several files can make two of them ask for the same target.
      if (choice === 'replace' && existing.kind === 'file' && !isFromBatch(existing.id)) {
        written.set(existing.id, job.item.id)
        return { type: 'replace', item: existing, metadata: { ...existing.meta, ...metadata, name: existing.meta.name } }
      }
      siblings = await this.list(parentId)
      signal.throwIfAborted()
    }
    return this.newTarget(job, parentId, metadata, siblings)
  }

  /** Reserves a name that neither the folder nor another upload uses. */
  private newTarget(job: Job, parentId: string | null, metadata: NodeMetadata, siblings: Listing): Target {
    const names = this.reserved.get(parentId)
    const isTaken = (key: string) => siblings.has(key) || (names?.get(key) ?? job.item.id) !== job.item.id
    const name = uniqueName(metadata.name, { has: isTaken })
    this.reserve(job, parentId, name)
    return { type: 'new', parentId, metadata: { ...metadata, name } }
  }

  private async upload(job: Job, signal: AbortSignal): Promise<void> {
    const { file } = job
    if (!file) throw new UserError(t('transfers.selectAgain'))
    const resumed = job.interrupted ? await this.prepareResume(job, file, job.interrupted) : job.prepared !== null
    if (!resumed) {
      const target = await this.chooseTarget(job, file, signal)
      if (!target) {
        this.update(job, { status: 'skipped' })
        return
      }
      const interrupted = this.adoptInterrupted(job, file, target)
      if (!interrupted || !(await this.prepareResume(job, file, interrupted))) await this.prepare(job, file, target)
    }
    const { prepared, target } = job
    if (!prepared || !target) throw new StaleUploadError()
    signal.throwIfAborted()
    const ran = await withUploadLock(prepared.state.contentId, () => this.transfer(job, file, prepared, target, signal))
    if (!ran) throw new UserError(t('transfers.runningElsewhere'))
  }

  /** Persists the sealed keys before the first chunk, as the protocol requires. */
  private async prepare(job: Job, file: File, target: Target) {
    const vault = getVault()
    const node = target.type === 'replace' ? target.item : { id: newId(), key: generateNodeKey() }
    const source = { size: file.size, modified: file.lastModified }
    const prepared = await prepareUpload(vault.vaultKey, vault, node, source, uploadLimits.chunkSize)
    const replaces = target.type === 'replace' ? (target.item.node.content?.id ?? null) : null
    await saveUploadDetails(prepared.state.contentId, node.id, node.key, { metadata: target.metadata, replaces })
    await (await this.keyStore()).saveUpload(prepared.state)
    job.prepared = prepared
    job.target = target
  }

  /** Returns null when the content ID is already in use, possibly by this very upload. */
  private async register(
    job: Job,
    { state, layout }: PreparedUpload,
    target: Target,
    signal: AbortSignal,
  ): Promise<Upload | null> {
    const body: CreateUploadRequest = {
      content_id: state.contentId,
      node_id: state.nodeId,
      parent_id: target.type === 'replace' ? target.item.parentId : target.parentId,
      chunk_size: layout.chunkSize,
      chunk_count: layout.chunkCount,
      encrypted_size: encryptedSize(layout),
    }
    const onWaiting = (waiting: boolean) => this.update(job, { waiting })
    try {
      return await withRetry(() => api.post<Upload>('/uploads', body, { signal }), { signal, onWaiting })
    } catch (error) {
      signal.throwIfAborted()
      if (hasCode(error, 'conflict')) return null
      if (!isTemporary(error) && !job.unconfirmed) await this.discard(job)
      throw error
    }
  }

  /** Starts over unless the file still holds what was already uploaded, so two versions never mix. */
  private async checkSource(
    file: File,
    { layout, nodeKey }: PreparedUpload,
    known: ReadonlyMap<number, Bytes>,
    pending: ReadonlySet<number>,
    signal: AbortSignal,
  ) {
    const uploaded = Array.from({ length: layout.chunkCount }, (_, index) => index).filter((index) => !pending.has(index))
    await forEachLimit(uploaded, uploadLimits.chunks, (index) =>
      this.chunkSlots.use(async () => {
        const sealed = known.get(index)
        const plaintext = await readChunk(file, layout, index)
        if (!sealed || !(await matchesPlaintextHash(nodeKey, layout.contentId, index, sealed, plaintext))) {
          throw new StaleUploadError()
        }
      }, signal),
    )
  }

  /** Stores the sealed file, so that the service worker can finish the upload without keys. */
  private async stage(job: Job, file: File, prepared: PreparedUpload, target: Target, store: KeyStore, isFresh: boolean) {
    const { layout, state } = prepared
    const { contentId, userId } = state
    const { signal } = job.controller
    if (!(await store.isStaged(userId, contentId))) {
      const others = this.jobs.filter((other) => other.staging)
      const bytes = others.reduce((sum, { item }) => sum + item.size, file.size)
      const { background } = uploadLimits
      const hasRoom = others.length < background.files && bytes <= background.bytes
      if (!isFresh || target.type !== 'new' || !hasRoom || !canUploadInBackground()) return
      job.staging = true
      try {
        const hashes = new Map<number, Bytes>()
        for (let index = 0; index < layout.chunkCount; index++) {
          signal.throwIfAborted()
          const chunk = await sealChunk(file, prepared, index)
          await store.stageChunk(userId, contentId, index, chunk)
          hashes.set(index, chunk.hash)
        }
        const commit = JSON.stringify(await sealCommit(prepared, hashes, target.metadata, null))
        await store.stageUpload({ userId, contentId, chunkCount: layout.chunkCount, commit })
      } catch {
        // For example a full disk; the page can still upload the file itself.
        job.staging = false
        await store.unstage(userId, contentId).catch(() => undefined)
        signal.throwIfAborted()
        return
      }
    }
    job.staging = true
    this.update(job, { background: true })
    this.pump()
  }

  private async transfer(job: Job, file: File, prepared: PreparedUpload, target: Target, signal: AbortSignal) {
    const { layout, state } = prepared
    const { contentId, userId } = state
    const store = await this.keyStore()
    const hashes = await store.getChunkHashes(userId, contentId)
    const registered = await this.register(job, prepared, target, signal)
    if (!registered) {
      const current = await fetchNode(state.nodeId)
      if (current?.node.content?.id !== contentId) {
        job.mustAsk = this.isChangedElsewhere(current, target)
        throw new StaleUploadError()
      }
      await this.finish(job, current.node)
      return
    }
    job.registered = true
    job.unconfirmed = false
    let { received } = registered
    if (hashes.size > 0) {
      const pending = new Set(pendingChunks(layout, hashes, received))
      await this.checkSource(file, prepared, await store.getPlaintextHashes(userId, contentId), pending, signal)
    }
    await this.stage(job, file, prepared, target, store, hashes.size === 0 && received.length === 0)
    const failed = new AbortController()
    const stop = AbortSignal.any([signal, failed.signal])
    const onWaiting = (waiting: boolean) => this.update(job, { waiting })

    const sendChunk = (index: number) =>
      this.chunkSlots.use(async () => {
        const staged = job.item.background ? await store.getStagedChunk(userId, contentId, index) : null
        // The record stays in this scope, so that every attempt sends the same bytes.
        const { record, hash, plaintextHash } = staged ?? (await sealChunk(file, prepared, index))
        const headers = { 'X-Chunk-SHA256': toHex(hash) }
        const path = `/uploads/${contentId}/chunks/${index}`
        await withRetry(() => api.putBytes(path, record, { signal: stop, headers }), { signal: stop, onWaiting, patient: true })
        await store.saveChunkHash(userId, contentId, index, hash, plaintextHash)
        hashes.set(index, hash)
        const { start, end } = chunkRange(layout, index)
        this.update(job, { sent: job.item.sent + end - start })
      }, stop)

    for (let attempt = 1; ; attempt++) {
      const pending = pendingChunks(layout, hashes, received)
      const missing = pending.reduce((sum, index) => {
        const { start, end } = chunkRange(layout, index)
        return sum + end - start
      }, 0)
      this.update(job, { status: 'uploading', sent: layout.plaintextSize - missing })
      try {
        await forEachLimit(pending, uploadLimits.chunks, async (index) => {
          try {
            await sendChunk(index)
          } catch (error) {
            failed.abort(error)
            throw error
          }
        })
      } catch (error) {
        signal.throwIfAborted()
        if (hasCode(error, 'not_found')) throw new StaleUploadError()
        throw error
      }
      this.update(job, { status: 'finishing', waiting: false })
      const node = await this.commit(job, prepared, target, hashes)
      if (node) {
        await this.finish(job, node)
        return
      }
      // The server lost a record, so whatever it does not list is sent again once.
      if (attempt > 1) throw new StaleUploadError()
      received = (await this.fetchUpload(contentId)).received
      if (pendingChunks(layout, hashes, received).length === 0) throw new StaleUploadError()
    }
  }

  private async fetchUpload(contentId: string): Promise<Upload> {
    try {
      return await withRetry(() => api.get<Upload>(`/uploads/${contentId}`))
    } catch (error) {
      throw hasCode(error, 'not_found') ? new StaleUploadError() : error
    }
  }

  /** Returns null when the server refuses the content itself. */
  private async commit(
    job: Job,
    prepared: PreparedUpload,
    target: Target,
    hashes: ReadonlyMap<number, Bytes>,
  ): Promise<Node | null> {
    const { state } = prepared
    const { contentId, nodeId } = state
    let { metadata } = target
    let base = target.type === 'replace' ? target.item : null
    const store = await this.keyStore()
    const onWaiting = (waiting: boolean) => this.update(job, { waiting })

    for (let attempt = 1; ; attempt++) {
      const body = await sealCommit(prepared, hashes, metadata, base)
      try {
        if (base) await preserve(store, state, base)
        const send = async () => {
          try {
            return await api.post<Node>(`/uploads/${contentId}/commit`, body)
          } catch (error) {
            // A later refusal says nothing about this attempt.
            if (isOutcomeUnknown(error)) job.unconfirmed = true
            throw error
          }
        }
        return await withRetry(send, { onWaiting })
      } catch (error) {
        const refused = hasCode(error, 'conflict')
        if (!refused && !hasCode(error, 'not_found')) throw error
        const current = await fetchNode(nodeId)
        if (current?.node.content?.id === contentId) return current.node
        job.unconfirmed = false
        job.mustAsk = this.isChangedElsewhere(current, target)
        await this.assertFolderExists(target)
        if (!refused) throw new StaleUploadError()
        if (!base) return null
        if (!current?.readable || current.node.trashed_at !== null) {
          job.mustAsk = true
          await this.discard(job)
          throw new UserError(t('transfers.replacedFileDeleted'))
        }
        if (current.node.content?.id !== base.node.content?.id) {
          job.mustAsk = true
          await this.discard(job)
          throw new UserError(t('transfers.changedElsewhere'))
        }
        if (current.node.revision === base.node.revision || attempt >= COMMIT_ATTEMPTS) return null
        base = current
        const { size, mime, modified } = metadata
        metadata = {
          ...current.meta,
          ...(size !== undefined && { size }),
          ...(mime !== undefined && { mime }),
          ...(modified !== undefined && { modified }),
        }
      }
    }
  }

  /** True when the file has content that the user has not decided about. */
  private isChangedElsewhere(current: FileItem | null, target: Target): boolean {
    const known = target.type === 'replace' ? target.item.node.content?.id : undefined
    return current !== null && current.node.content?.id !== known
  }

  private async assertFolderExists(target: Target) {
    if (target.type !== 'new' || target.parentId === null) return
    const folder = await fetchNode(target.parentId)
    if (folder?.node.trashed_at === null) return
    throw new UserError(t('transfers.folderDeleted'))
  }

  private async finish(job: Job, node: Node) {
    const [item] = await nodeStore.apply([node])
    await this.addToListing(item)
    job.batch.written.set(node.id, job.item.id)
    const isReplaced = job.target?.type === 'replace'
    const state = job.prepared?.state
    await this.forget(job)
    const replaced = isReplaced && !state?.replaced
    this.update(job, { status: 'done', sent: job.item.size, waiting: false, error: null, replaced })
    // Lets the browser release the file.
    job.file = null
  }

  /** Removes the local state only; whatever fails here is repeated at the next start. */
  private async forget(job: Job) {
    const state = job.prepared?.state ?? job.interrupted?.state
    job.prepared = null
    job.interrupted = null
    job.target = null
    job.registered = false
    job.unconfirmed = false
    if (state) await this.cleanUp(state).catch(() => undefined)
  }

  /** The record of the upload goes last, because it leads to the copy of the replaced version. */
  private async cleanUp(state: UploadState) {
    const store = await this.keyStore()
    await trashCopy(store, state)
    deleteUploadDetails(state.contentId)
    await store.deleteUpload(state.userId, state.contentId)
  }

  /** Gives up the content ID here and on the server. */
  private async discard(job: Job) {
    const contentId = job.prepared?.state.contentId ?? job.interrupted?.state.contentId
    // An upload that stays behind expires on the server.
    if (contentId) await api.delete(`/uploads/${contentId}`).catch(() => undefined)
    await this.forget(job)
  }

  /** Lists uploads that were running when the page was closed, and counts those that continue without it. */
  restore(): Promise<number> {
    this.restoring ??= this.findInterrupted().catch(() => {
      this.restoring = null
      return 0
    })
    return this.restoring
  }

  private async findInterrupted(): Promise<number> {
    const vault = getVault()
    this.userId = vault.userId
    const store = await this.keyStore()
    const states = await store.listUploads(vault.userId)
    if (states.length === 0) return 0
    const { uploads } = await api.get<{ uploads: Upload[] }>('/uploads')
    const onServer = new Map(uploads.map((upload) => [upload.content_id, upload]))
    let continued = 0
    for (const state of states) {
      if (this.jobs.some((job) => job.prepared?.state.contentId === state.contentId)) continue
      // An upload whose lock is taken belongs to another tab.
      await withUploadLock(state.contentId, async () => {
        const upload = onServer.get(state.contentId)
        const isCurrent = upload !== undefined && state.vaultVersion === vault.vaultVersion
        if (isCurrent && (await this.continueInBackground(store, state))) continued++
        else await this.addInterrupted(vault, store, state, upload)
      })
    }
    return continued
  }

  private async continueInBackground(store: KeyStore, { userId, contentId }: UploadState): Promise<boolean> {
    if (!(await store.isStaged(userId, contentId))) return false
    if (await requestBackgroundUploads()) return true
    await store.unstage(userId, contentId)
    return false
  }

  private async addInterrupted(vault: Vault, store: KeyStore, state: UploadState, upload: Upload | undefined) {
    if (!upload || state.vaultVersion !== vault.vaultVersion) {
      if (upload) await api.delete(`/uploads/${state.contentId}`).catch(() => undefined)
      await this.cleanUp(state).catch(() => undefined)
      return
    }
    await trashCopy(store, state).catch(() => undefined)
    const details = await openNodeKey(vault.vaultKey, state.nodeKeyEnvelope, state.userId, state.nodeId)
      .then((key) => loadUploadDetails(state.contentId, state.nodeId, key))
      .catch(() => null)
    if (this.userId !== vault.userId) return
    const job = this.createJob(null, [], newBatch(upload.parent_id), {
      name: details && toDisplayName(details.metadata.name),
      size: state.sourceSize,
      modified: state.sourceModified,
      sent: Math.min(state.sourceSize, upload.received.length * state.chunkSize),
      status: 'interrupted',
    })
    job.interrupted = { state, parentId: upload.parent_id, details }
    this.jobs.push(job)
    this.emit()
  }

  /** Continues an interrupted upload when the same file is uploaded to the same place again. */
  private adoptInterrupted(job: Job, file: File, target: Target): Interrupted | null {
    const parentId = target.type === 'new' ? target.parentId : target.item.parentId
    const match = this.jobs.find(
      ({ item, interrupted }) =>
        item.status === 'interrupted' &&
        interrupted?.details?.metadata.name === target.metadata.name &&
        interrupted.parentId === parentId &&
        interrupted.state.sourceSize === file.size &&
        interrupted.state.sourceModified === file.lastModified &&
        (target.type === 'new' || interrupted.state.nodeId === target.item.id),
    )
    if (!match) return null
    job.interrupted = match.interrupted
    match.interrupted = null
    this.remove(match)
    return job.interrupted
  }

  /** Returns false after giving up an upload that cannot be continued safely. */
  private async prepareResume(job: Job, file: File, { state, parentId, details }: Interrupted): Promise<boolean> {
    const vault = getVault()
    const source = { size: file.size, modified: file.lastModified }
    const prepared = await resumeUpload(vault.vaultKey, vault, state, source)
    const existing = await fetchNode(state.nodeId)
    if (!prepared || (existing && (!existing.readable || existing.node.content?.id !== details?.replaces))) {
      await this.discard(job)
      return false
    }
    const metadata = details?.metadata ?? describeFile(file)
    job.target = existing?.readable
      ? { type: 'replace', item: existing, metadata: { ...existing.meta, ...describeFile(file), name: existing.meta.name } }
      : this.newTarget(job, parentId, metadata, await this.list(parentId))
    job.prepared = prepared
    job.interrupted = null
    return true
  }

  /** Returns why the file cannot continue the upload, or null when it does. */
  resume(id: string, file: File): string | null {
    const job = this.jobs.find((entry) => entry.item.id === id)
    if (!job?.interrupted) return t('transfers.cannotResume')
    if (file.size !== job.item.size || file.lastModified !== job.item.modified) {
      return t('transfers.notSameFile')
    }
    job.file = file
    this.update(job, { status: 'queued', name: job.item.name ?? toDisplayName(toStoredName(file.name)) })
    this.pump()
    return null
  }

  retry(id: string) {
    const job = this.jobs.find((entry) => entry.item.id === id)
    if (job?.item.status !== 'failed' || !job.file) return
    this.listings.clear()
    this.update(job, { status: 'queued', error: null })
    this.pump()
  }

  private remove(job: Job) {
    this.jobs = this.jobs.filter((entry) => entry !== job)
    this.emit()
  }

  /** Cancels or discards an upload; one that is being registered can no longer be stopped. */
  async cancel(id: string): Promise<void> {
    const job = this.jobs.find((entry) => entry.item.id === id)
    if (!job || job.item.status === 'finishing') return
    if (job.unconfirmed && (await this.wasStored(job))) return
    job.controller.abort()
    this.remove(job)
    const hasWork = this.jobs.some(({ batch, item }) => batch === job.batch && item.status !== 'done' && item.status !== 'skipped')
    if (!hasWork && !this.adding.has(job.batch)) job.batch.controller.abort()
    this.release(job)
    await this.discard(job)
  }

  /** Looks for the file before an upload with an unknown outcome is thrown away. */
  private async wasStored(job: Job): Promise<boolean> {
    const state = job.prepared?.state
    if (!state) return false
    this.update(job, { status: 'finishing', error: null })
    try {
      const current = await fetchNode(state.nodeId, 1)
      if (current?.node.content?.id !== state.contentId) return false
      await this.finish(job, current.node)
    } catch {
      this.update(job, { status: 'failed', error: t('transfers.unconfirmed') })
    }
    return true
  }

  async cancelAll(): Promise<void> {
    await Promise.all(this.snapshot.filter(({ status }) => !ended(status)).map(({ id }) => this.cancel(id)))
  }

  /** Removes finished entries; failed and interrupted ones need a decision. */
  clearFinished() {
    this.jobs = this.jobs.filter(({ item }) => item.status !== 'done' && item.status !== 'skipped')
    this.emit()
  }
}

export const isActive = ({ status }: UploadItem) => !ended(status)

export const uploadQueue = new UploadQueue()
