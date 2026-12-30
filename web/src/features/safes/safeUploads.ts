import { describeError, UserError } from '@/features/files/errors'
import { mimeOf } from '@/features/files/fileType'
import { nameKey, toDisplayName, toStoredName } from '@/features/files/names'
import { readContent, type RemoteFile } from '@/features/files/remoteFile'
import type { Collected } from '@/features/uploads/collect'
import type { UploadItem } from '@/features/uploads/uploadQueue'
import { t } from '@/i18n'
import { api } from '@/services/api/client'
import {
  encryptChunk,
  generateContentKey,
  IntegrityError,
  newId,
  recordsRoot,
  SAFE_BLOCK_SIZE,
  safeBlockId,
  safeLayout,
  toHex,
  type Bytes,
} from '@/services/crypto'
import { forEachLimit, Semaphore } from '@/utils/pool'
import { withRetry } from '@/utils/retry'
import { addEntries, childrenOf, type SafeBuild, type SafeEntry } from './safeIndex'
import { safeSessions } from './safeSession'

const FILES = 3
/** Blocks held in memory across all files. */
const BLOCKS = 8
const EMIT_DELAY = 50

export type SafeSource = { type: 'local'; file: File } | { type: 'remote'; file: RemoteFile }

interface NewFile {
  source: SafeSource
  name: string
  size: number
  mime: string | undefined
  modified: number
  added?: number
  description?: string | undefined
  /** Names of folders below the target, which are created where they are missing. */
  path: readonly string[]
  parentId: string | null
  /** Called once the vault holds the file. */
  onStored?: () => void
}

interface Job extends NewFile {
  item: UploadItem
  safeId: string
  controller: AbortController
  running: boolean
  /** Lets a locked vault drop its key; held from the start, so that waiting files are not lost. */
  release: () => void
  /** IDs for folders that this batch creates, so that repeating a change creates nothing twice. */
  folderIds: Map<string, string>
  /** Called whenever no file of the batch is on its way any more. */
  onIdle: (() => void) | undefined
}

const ended = ({ status }: UploadItem) => status === 'done' || status === 'failed'

/** Finds or adds the folders of a path, then puts the file into the last one. */
const addFile =
  (entry: SafeEntry, path: readonly string[], folderIds: Map<string, string>): SafeBuild =>
  (tree) => {
    let { parentId } = entry
    const folders: SafeEntry[] = []
    path.forEach((name, depth) => {
      const known = childrenOf(tree, parentId).find((other) => !other.file && nameKey(other.name) === nameKey(name))
      if (known && folders.length === 0) {
        parentId = known.id
        return
      }
      // The separator cannot be part of a stored name.
      const key = path.slice(0, depth + 1).map(nameKey).join('/')
      const id = folderIds.get(key) ?? newId()
      folderIds.set(key, id)
      folders.push({ id, parentId, name, modified: entry.added, added: entry.added, file: null })
      parentId = id
    })
    return addEntries([...folders, { ...entry, parentId }])(tree)
  }

export class SafeUploads {
  private jobs: Job[] = []
  private snapshot: readonly UploadItem[] = []
  private readonly listeners = new Set<() => void>()
  private readonly lossListeners = new Set<(count: number) => void>()
  private emitTimer: ReturnType<typeof setTimeout> | null = null
  private readonly blockSlots = new Semaphore(BLOCKS)

  constructor() {
    safeSessions.onClose((safeId) => {
      const jobs = this.jobs.filter((job) => job.safeId === safeId)
      if (jobs.length === 0) return
      jobs.forEach(({ controller }) => controller.abort())
      this.jobs = this.jobs.filter((job) => job.safeId !== safeId)
      this.emit()
      const failed = jobs.filter(({ item }) => item.status === 'failed').length
      if (failed > 0) this.lossListeners.forEach((listener) => listener(failed))
    })
  }

  /** Reports how many failed files left the list because their vault was locked, which hides their names. */
  onLoss(listener: (count: number) => void) {
    this.lossListeners.add(listener)
    return () => {
      this.lossListeners.delete(listener)
    }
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

  /** Rejects only when an empty folder could not be created. */
  async addLocal(safeId: string, { files, folders }: Collected, parentId: string | null): Promise<void> {
    this.add(
      safeId,
      files.map(({ file, path }) => ({
        source: { type: 'local', file },
        name: toStoredName(file.name),
        size: file.size,
        mime: mimeOf(file),
        modified: file.lastModified,
        path,
        parentId,
      })),
    )
    const now = Date.now()
    for (const path of folders) {
      const name = path.at(-1)
      if (name === undefined) continue
      const folder: SafeEntry = { id: newId(), parentId, name, modified: now, added: now, file: null }
      await safeSessions.change(safeId, addFile(folder, path.slice(0, -1), new Map()))
    }
  }

  add(safeId: string, files: readonly NewFile[], onIdle?: () => void) {
    const batch = newId()
    const folderIds = new Map<string, string>()
    const jobs = files.map((file): Job => ({
      ...file,
      item: {
        id: newId(),
        batch,
        name: toDisplayName(file.name),
        size: file.size,
        modified: file.modified,
        sent: 0,
        status: 'queued',
        waiting: false,
        error: null,
        conflict: null,
        replaced: false,
        background: false,
      },
      safeId,
      controller: new AbortController(),
      running: false,
      release: safeSessions.hold(safeId),
      folderIds,
      onIdle,
    }))
    this.jobs.push(...jobs)
    this.emit()
    this.pump()
  }

  private pump() {
    let running = this.jobs.filter((job) => job.running).length
    for (const job of this.jobs) {
      if (running >= FILES) return
      if (job.item.status !== 'queued' || job.running) continue
      running++
      void this.run(job)
    }
  }

  private async run(job: Job) {
    job.running = true
    const { signal } = job.controller
    const blocks: string[] = []
    try {
      this.update(job, { status: 'uploading', sent: 0, error: null })
      const { maxFileBytes } = safeSessions.getList()
      if (maxFileBytes > 0 && job.size > maxFileBytes) throw new UserError(t('errors.fileTooLarge'))
      const entry = await this.send(job, blocks, signal)
      signal.throwIfAborted()
      this.update(job, { status: 'finishing', waiting: false })
      await safeSessions.change(job.safeId, addFile(entry, job.path, job.folderIds))
      this.update(job, { status: 'done', sent: job.size })
      job.onStored?.()
    } catch (error) {
      if (!signal.aborted) this.update(job, { status: 'failed', waiting: false, error: this.describe(error) })
      // Blocks that stay behind expire on the server, and it keeps those that the index refers to.
      if (blocks.length > 0) void api.post(`/safes/${job.safeId}/discard`, { blocks }).catch(() => undefined)
    } finally {
      job.running = false
      job.release()
      this.pump()
      this.reportIdle(job)
    }
  }

  private describe(error: unknown): string {
    if (error instanceof DOMException && error.name === 'NotReadableError') return t('transfers.notReadable')
    return describeError(error)
  }

  private async send(job: Job, blocks: string[], signal: AbortSignal): Promise<SafeEntry> {
    const { source, size, mime, safeId } = job
    const id = newId()
    const key = generateContentKey()
    const layout = safeLayout(id, size)
    const hashes = new Array<Bytes>(layout.chunkCount)
    const failed = new AbortController()
    const stop = AbortSignal.any([signal, failed.signal])
    const onWaiting = (waiting: boolean) => this.update(job, { waiting })

    const sendBlock = async (index: number, plaintext: Bytes) => {
      let block = plaintext
      if (plaintext.length < SAFE_BLOCK_SIZE) {
        block = new Uint8Array(SAFE_BLOCK_SIZE)
        block.set(plaintext)
      }
      // The record stays in this scope, so that every attempt sends the same bytes.
      const { record, hash } = await encryptChunk(key, layout, index, block)
      const blockId = await safeBlockId(key, index)
      blocks.push(blockId)
      const headers = { 'X-Chunk-SHA256': toHex(hash) }
      await withRetry(() => api.putBytes(`/safes/${safeId}/blocks/${blockId}`, record, { signal: stop, headers }), { signal: stop, onWaiting, patient: true })
      hashes[index] = hash
      this.update(job, { sent: job.item.sent + plaintext.length })
    }
    const guarded = async (work: () => Promise<void>) => {
      try {
        await this.blockSlots.use(work, stop)
      } catch (error) {
        failed.abort(error)
        throw error
      }
    }

    if (source.type === 'local') {
      const indexes = Array.from({ length: layout.chunkCount }, (_, index) => index)
      await forEachLimit(indexes, BLOCKS, (index) =>
        guarded(async () => {
          const start = index * SAFE_BLOCK_SIZE
          const plaintext = new Uint8Array(await source.file.slice(start, start + SAFE_BLOCK_SIZE).arrayBuffer())
          if (plaintext.length !== Math.min(SAFE_BLOCK_SIZE, size - start)) throw new UserError(t('transfers.changedDuringUpload'))
          await sendBlock(index, plaintext)
        }),
      )
    } else {
      await this.sendRemote(source.file, size, stop, (index, plaintext) => guarded(() => sendBlock(index, plaintext)))
    }
    return {
      id,
      parentId: job.parentId,
      name: job.name,
      modified: job.modified,
      added: job.added ?? Date.now(),
      ...(job.description && { description: job.description }),
      file: { size, ...(mime !== undefined && { mime }), key, root: await recordsRoot(hashes) },
    }
  }

  /** Cuts a decrypted file into blocks; resolves only after the whole file has passed its checks. */
  private async sendRemote(file: RemoteFile, size: number, signal: AbortSignal, sendBlock: (index: number, plaintext: Bytes) => Promise<void>) {
    const running = new Set<Promise<void>>()
    let block = new Uint8Array(SAFE_BLOCK_SIZE)
    let filled = 0
    let index = 0
    let total = 0
    const flush = async () => {
      while (running.size >= FILES) await Promise.race(running)
      const sending = sendBlock(index++, block.subarray(0, filled))
      const tracked = sending.finally(() => running.delete(tracked))
      tracked.catch(() => undefined)
      running.add(tracked)
      block = new Uint8Array(SAFE_BLOCK_SIZE)
      filled = 0
    }
    const write = async (plaintext: Bytes) => {
      total += plaintext.length
      if (total > size) throw new IntegrityError('The file is larger than announced')
      for (let offset = 0; offset < plaintext.length; ) {
        const part = plaintext.subarray(offset, offset + SAFE_BLOCK_SIZE - filled)
        block.set(part, filled)
        filled += part.length
        offset += part.length
        if (filled === SAFE_BLOCK_SIZE) await flush()
      }
    }
    try {
      await readContent(file, { write, complete: () => undefined, abort: () => undefined }, { signal })
      if (total !== size) throw new IntegrityError('The file is shorter than announced')
      if (filled > 0 || index === 0) await flush()
    } finally {
      await Promise.allSettled(running)
    }
    signal.throwIfAborted()
  }

  retry(id: string) {
    const job = this.jobs.find((entry) => entry.item.id === id)
    if (job?.item.status !== 'failed') return
    job.release = safeSessions.hold(job.safeId)
    this.update(job, { status: 'queued', error: null })
    this.pump()
  }

  /** One that is being added to the index can no longer be stopped. */
  cancel(id: string) {
    const job = this.jobs.find((entry) => entry.item.id === id)
    if (!job || job.item.status === 'finishing') return
    job.controller.abort()
    this.jobs = this.jobs.filter((entry) => entry !== job)
    this.emit()
    if (job.running) return
    job.release()
    this.reportIdle(job)
  }

  private reportIdle({ item, onIdle }: Job) {
    if (!this.jobs.some((other) => other.item.batch === item.batch && !ended(other.item))) onIdle?.()
  }

  clearFinished() {
    this.jobs = this.jobs.filter(({ item }) => item.status !== 'done')
    this.emit()
  }
}

export const safeUploads = new SafeUploads()
