import { describeError, UserError } from '@/features/files/errors'
import type { FileItem } from '@/features/files/item'
import { toDisplayName } from '@/features/files/names'
import { loadTree, type TreeNode, withoutNested } from '@/features/files/operations'
import { remoteFile } from '@/features/files/remoteFile'
import { t } from '@/i18n'
import { newId } from '@/services/crypto'
import { onVaultChange, peekVault } from '@/services/vault/session'
import { Semaphore } from '@/utils/pool'
import { createArchive } from './archive'
import {
  canSaveFolders,
  chooseSave,
  chooseSaveWithoutDialog,
  createLocalFolder,
  type Downloadable,
  pickFolder,
  type Save,
  saveInFolder,
} from './targets'
import { releaseTemporaryDownloads } from './temporaryFiles'

const PARALLEL = 2
const EMIT_DELAY = 50

export interface DownloadItem {
  id: string
  name: string
  size: number
  received: number
  status: 'queued' | 'downloading' | 'done' | 'failed'
  waiting: boolean
  error: string | null
}

interface Job {
  item: DownloadItem
  file: Downloadable
  save: Save
  controller: AbortController
}

export class DownloadQueue {
  private jobs: Job[] = []
  private snapshot: readonly DownloadItem[] = []
  private readonly listeners = new Set<() => void>()
  /** How often each vault was locked. */
  private readonly closings = new Map<string, number>()
  private readonly slots = new Semaphore(PARALLEL)
  private emitTimer: ReturnType<typeof setTimeout> | null = null

  constructor() {
    onVaultChange(() => {
      if (peekVault()) return
      releaseTemporaryDownloads()
      this.jobs.forEach((job) => job.controller.abort())
      this.jobs = []
      this.emit()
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

  private update(job: Job, change: Partial<DownloadItem>) {
    job.item = { ...job.item, ...change }
    this.emit()
  }

  private enqueue(file: Downloadable, save: Save) {
    const job: Job = {
      item: {
        id: newId(),
        name: toDisplayName(file.name),
        size: file.size,
        received: 0,
        status: 'queued',
        waiting: false,
        error: null,
      },
      file,
      save,
      controller: new AbortController(),
    }
    this.jobs.push(job)
    this.emit()
    void this.run(job)
  }

  private async run(job: Job) {
    const { signal } = job.controller
    try {
      await this.slots.use(async () => {
        this.update(job, { status: 'downloading' })
        await job.save(job.file, {
          signal,
          onProgress: (received) => this.update(job, { received }),
          onWaiting: (waiting) => this.update(job, { waiting }),
        })
      }, signal)
      this.update(job, { status: 'done', waiting: false })
    } catch (error) {
      if (!signal.aborted) this.update(job, { status: 'failed', waiting: false, error: this.describe(error) })
    }
  }

  private describe(error: unknown): string {
    if (error instanceof DOMException && error.name === 'QuotaExceededError') return t('transfers.noSpace')
    if (error instanceof DOMException && error.name === 'NotAllowedError') return t('transfers.savingNotAllowed')
    return describeError(error)
  }

  /** Refuses files from a vault that was locked while the dialog was open, because their keys are gone. */
  private async chooseSave(file: Downloadable): Promise<Save | null> {
    const closings = () => this.closings.get(file.safeId ?? '')
    const before = closings()
    const save = await chooseSave(file)
    if (!save || closings() === before) return save
    // An attempt that is aborted from the start removes the empty file that the dialog created.
    await save(file, { signal: AbortSignal.abort() }).catch(() => undefined)
    throw new UserError(t('safes.closed'))
  }

  /** Call it directly in a click handler; large files open a dialog. */
  async startFile(file: Downloadable): Promise<void> {
    const save = await this.chooseSave(file)
    if (save) this.enqueue(file, save)
  }

  /** Call it directly in a click handler; returns how many unreadable items were left out. */
  async start(items: readonly FileItem[]): Promise<number> {
    const readable = items.filter((item) => item.readable)
    const skipped = items.length - readable.length
    const files = readable.flatMap((item) => (item.kind === 'file' ? (remoteFile(item) ?? []) : []))
    const [single] = files
    if (single && readable.length === 1) {
      await this.startFile(single)
      return skipped
    }
    if (files.length < readable.length) {
      if (!canSaveFolders()) throw new UserError(t('transfers.foldersUnsupported'))
      const target = await pickFolder()
      if (!target) return 0
      return skipped + (await this.saveTrees(await Promise.all(readable.map((item) => loadTree(item))), target))
    }
    files.forEach((file) => this.enqueue(file, chooseSaveWithoutDialog(file)))
    return skipped
  }

  /** Call it directly in a click handler; returns how many unreadable items were left out. */
  async startZip(items: readonly FileItem[]): Promise<number> {
    return this.startZipOf(await Promise.all((await withoutNested(items)).map((item) => loadTree(item))))
  }

  /** The same for files and folders that are loaded already. */
  async startZipOf(trees: readonly TreeNode[], safeId?: string): Promise<number> {
    const { archive, skipped } = createArchive(trees, safeId)
    const save = await this.chooseSave(archive)
    if (!save) return 0
    this.enqueue(archive, save)
    return skipped
  }

  private async saveTrees(trees: readonly TreeNode[], folder: FileSystemDirectoryHandle): Promise<number> {
    let skipped = 0
    for (const { item, children } of trees) {
      if (!item.readable) {
        skipped++
        continue
      }
      if (item.kind === 'folder') {
        skipped += await this.saveTrees(children, await createLocalFolder(folder, item.meta.name))
        continue
      }
      const file = remoteFile(item)
      if (file) this.enqueue(file, saveInFolder(folder))
    }
    return skipped
  }

  retry(id: string) {
    const job = this.jobs.find((entry) => entry.item.id === id)
    if (job?.item.status !== 'failed') return
    this.update(job, { status: 'queued', received: 0, error: null })
    void this.run(job)
  }

  cancel(id: string) {
    this.jobs.find((entry) => entry.item.id === id)?.controller.abort()
    this.jobs = this.jobs.filter((entry) => entry.item.id !== id)
    this.emit()
  }

  clearFinished() {
    this.jobs = this.jobs.filter(({ item }) => item.status !== 'done')
    this.emit()
  }

  isBusyWith(safeId: string): boolean {
    return this.jobs.some(({ item, file }) => isActiveDownload(item) && file.safeId === safeId)
  }

  /** Stops downloads from a vault and removes their names from the list. */
  forget(safeId: string) {
    this.closings.set(safeId, (this.closings.get(safeId) ?? 0) + 1)
    // Finished downloads may have left the list long before their temporary files are deleted.
    releaseTemporaryDownloads()
    const jobs = this.jobs.filter(({ file }) => file.safeId === safeId)
    if (jobs.length === 0) return
    jobs.forEach(({ controller }) => controller.abort())
    this.jobs = this.jobs.filter((job) => !jobs.includes(job))
    this.emit()
  }
}

export const isActiveDownload = ({ status }: DownloadItem) => status === 'queued' || status === 'downloading'

export const downloadQueue = new DownloadQueue()
