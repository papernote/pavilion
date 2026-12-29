import type { FileItem, ReadableItem } from '@/features/files/item'
import { labelledName } from '@/features/files/names'
import { nodeStore } from '@/features/files/nodeStore'
import { copyVersion } from '@/features/files/operations'
import { t } from '@/i18n'
import { api, ApiError } from '@/services/api/client'
import type { Node } from '@/services/api/types'
import { type KeyStore, newId, type ReplacedCopy, type UploadState } from '@/services/crypto'
import { withRetry } from '@/utils/retry'

const isMissing = (error: unknown) => error instanceof ApiError && error.code === 'not_found'

export async function fetchNode(id: string, attempts?: number): Promise<FileItem | null> {
  try {
    return await withRetry(() => nodeStore.fetchItem(id), attempts === undefined ? {} : { attempts })
  } catch (error) {
    if (isMissing(error)) return null
    throw error
  }
}

/** False once somebody renamed, moved, edited or restored the copy, because each raises its revision. */
const isUntouched = ({ node }: FileItem, copy: ReplacedCopy) =>
  node.trashed_at === null && node.revision === 1 && node.parent_id === copy.parentId && node.content?.id === copy.contentId

/** Checks the parents too, because the server marks only the folder that was trashed and not its contents. */
async function isLive(id: string): Promise<boolean> {
  for (let next: string | null = id; next !== null; ) {
    const item: FileItem | null = await fetchNode(next)
    if (item?.node.trashed_at !== null) return false
    next = item.parentId
  }
  return true
}

const two = (value: number) => String(value).padStart(2, '0')

function timestamp(date: Date): string {
  const day = [date.getFullYear(), two(date.getMonth() + 1), two(date.getDate())].join('-')
  return `${day} ${[date.getHours(), date.getMinutes(), date.getSeconds()].map(two).join('.')}`
}

/** Copies the version that is about to be replaced; a repeated commit uses the copy that already exists. */
export async function preserve(store: KeyStore, state: UploadState, source: ReadableItem): Promise<void> {
  const contentId = source.node.content?.id
  if (contentId === undefined) return
  const known = state.replaced
  if (known) {
    const isCurrent = known.contentId === contentId && known.parentId === source.parentId
    const found = isCurrent ? await fetchNode(known.id) : null
    if (found && isUntouched(found, known)) return
    await trashCopy(store, state)
  }
  // Without this record an interruption would leave a copy that looks like a new file.
  state.replaced = { id: newId(), parentId: source.parentId, contentId }
  await store.saveUpload(state)
  const name = labelledName(source.meta.name, t('transfers.replacedLabel', { time: timestamp(new Date()) }))
  await copyVersion(source, state.replaced.id, source.parentId, name)
}

/** Trashes the copy unless it is the only version left, and forgets it, so that a restored one belongs to the user. */
export async function trashCopy(store: KeyStore, state: UploadState): Promise<void> {
  const copy = state.replaced
  if (!copy) return
  const found = await fetchNode(copy.id)
  if (found && isUntouched(found, copy) && (await isLive(state.nodeId))) {
    try {
      await nodeStore.apply([await withRetry(() => api.post<Node>(`/nodes/${copy.id}/trash`))])
    } catch (error) {
      if (!isMissing(error)) throw error
    }
  }
  delete state.replaced
  await store.saveUpload(state)
}
