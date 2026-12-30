import { type DownloadItem, downloadQueue, isActiveDownload } from '@/features/downloads/downloadQueue'
import { categoryOf, type FileCategory } from '@/features/files/fileType'
import { isActive, type UploadItem, uploadQueue } from '@/features/uploads/uploadQueue'
import type { Translate } from '@/i18n'
import { formatBytes } from '@/utils/formatBytes'
import { formatDateTime } from '@/utils/formatDate'

export type TransferState = 'waiting' | 'active' | 'attention' | 'done' | 'skipped'

export type TransferDirection = 'up' | 'down' | 'both'

export interface Transfer {
  id: string
  direction: 'up' | 'down'
  name: string
  category: FileCategory
  detail: string
  state: TransferState
  /** Percent, or null while nothing is transferred. */
  progress: number | null
  onRetry?: () => void
  onSelectFile?: (file: File) => string | null
  onCancel?: () => void
}

const priority: Record<TransferState, number> = { attention: 0, active: 1, waiting: 2, skipped: 3, done: 4 }

export const byPriority = (a: Transfer, b: Transfer) => priority[a.state] - priority[b.state]

const sum = (values: readonly number[]) => values.reduce((total, value) => total + value, 0)
const percent = (part: number, size: number) => (size > 0 ? Math.min(100, (part / size) * 100) : 100)
const amount = (part: number, size: number, t: Translate) =>
  t('transfers.amount', { part: formatBytes(part), size: formatBytes(size) })
const waitingDetail = (t: Translate) =>
  navigator.onLine ? t('transfers.connectionProblem') : t('transfers.waitingForConnection')

function uploadDetail({ status, waiting, sent, size, error, modified, replaced }: UploadItem, t: Translate): string {
  if (waiting) return waitingDetail(t)
  switch (status) {
    case 'queued':
      return t('transfers.waiting')
    case 'preparing':
      return t('transfers.preparing')
    case 'conflict':
      return t('transfers.needsDecision')
    case 'uploading':
      return amount(sent, size, t)
    case 'finishing':
      return t('transfers.finishing')
    case 'done':
      return replaced
        ? t('transfers.uploadedReplaced', { size: formatBytes(size) })
        : t('transfers.uploaded', { size: formatBytes(size) })
    case 'skipped':
      return t('transfers.skipped')
    case 'failed':
      return error ?? t('transfers.uploadFailed')
    case 'interrupted':
      return t('transfers.interrupted', {
        part: formatBytes(sent),
        size: formatBytes(size),
        date: formatDateTime(modified),
      })
  }
}

const uploadStates: Record<UploadItem['status'], TransferState> = {
  queued: 'waiting',
  preparing: 'waiting',
  conflict: 'waiting',
  uploading: 'active',
  finishing: 'active',
  done: 'done',
  skipped: 'skipped',
  failed: 'attention',
  interrupted: 'attention',
}

/** Uploads into a vault have a queue of their own. */
type UploadControls = Pick<typeof uploadQueue, 'retry'> & { cancel: (id: string) => unknown }

export function uploadRow(upload: UploadItem, t: Translate, queue: UploadControls = uploadQueue): Transfer {
  const { id, status, sent, size } = upload
  return {
    id,
    direction: 'up',
    name: upload.name ?? t('transfers.unfinishedUpload'),
    category: categoryOf(upload.name ?? ''),
    detail: uploadDetail(upload, t),
    state: uploadStates[status],
    progress: status === 'uploading' || status === 'finishing' ? percent(sent, size) : null,
    ...(status === 'failed' && { onRetry: () => queue.retry(id) }),
    ...(status === 'interrupted' && { onSelectFile: (file: File) => uploadQueue.resume(id, file) }),
    ...(status !== 'done' && status !== 'skipped' && status !== 'finishing' && { onCancel: () => void queue.cancel(id) }),
  }
}

const downloadStates: Record<DownloadItem['status'], TransferState> = {
  queued: 'waiting',
  downloading: 'active',
  done: 'done',
  failed: 'attention',
}

function downloadDetail({ status, waiting, received, size, error }: DownloadItem, t: Translate): string {
  if (waiting) return waitingDetail(t)
  if (status === 'failed') return error ?? t('transfers.downloadFailed')
  if (status === 'queued') return t('transfers.waiting')
  return status === 'done' ? t('transfers.downloaded', { size: formatBytes(size) }) : amount(received, size, t)
}

export function downloadRow(download: DownloadItem, t: Translate): Transfer {
  const { id, status, received, size, name } = download
  return {
    id,
    direction: 'down',
    name,
    category: categoryOf(name),
    detail: downloadDetail(download, t),
    state: downloadStates[status],
    progress: status === 'downloading' ? percent(received, size) : null,
    ...(status === 'failed' && { onRetry: () => downloadQueue.retry(id) }),
    ...(status !== 'done' && { onCancel: () => downloadQueue.cancel(id) }),
  }
}

function finishedTitle(attention: number, skipped: number, t: Translate): string {
  if (attention > 0) {
    return skipped > 0
      ? t('transfers.needAttentionSkipped', { count: attention, skipped })
      : t('transfers.needAttention', { count: attention })
  }
  return skipped > 0 ? t('transfers.finishedSkipped', { count: skipped }) : t('transfers.finished')
}

export type TransferSummary = ReturnType<typeof summarize>

/** What the head of the transfer list shows. */
export function summarize(uploads: readonly UploadItem[], downloads: readonly DownloadItem[], rows: readonly Transfer[], t: Translate) {
  const up = uploads.filter(isActive)
  const down = downloads.filter(isActiveDownload)
  const active = up.length + down.length
  const attention = rows.filter((row) => row.state === 'attention').length
  const batches = new Set(up.map(({ batch }) => batch))
  // Finished files of a running upload still count, otherwise the progress would jump back.
  const done = sum(uploads.filter(({ status, batch }) => status === 'done' && batches.has(batch)).map(({ size }) => size))
  const total = done + sum([...up, ...down].map(({ size }) => size))
  const moved = done + sum(up.map(({ sent }) => sent)) + sum(down.map(({ received }) => received))
  const activeKey =
    down.length === 0 ? 'transfers.uploadingFiles' : up.length === 0 ? 'transfers.downloadingFiles' : 'transfers.transferringFiles'
  const skipped = rows.filter((row) => row.state === 'skipped').length
  const title = active > 0 ? t(activeKey, { count: active }) : finishedTitle(attention, skipped, t)
  const direction: TransferDirection = down.length === 0 ? 'up' : up.length === 0 ? 'down' : 'both'
  const state: TransferState = active > 0 ? 'active' : attention > 0 ? 'attention' : 'done'
  return { state, direction, progress: percent(moved, total), total, title }
}
