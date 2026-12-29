import type { FileItem, ReadableItem } from '@/features/files/item'
import { loadTree, type TreeNode, withoutNested } from '@/features/files/operations'
import { t } from '@/i18n'
import { AccountError } from '@/services/auth/errors'

/** Also the limit of the server. */
export const MAX_ITEMS = 2000

export interface ShareSelection {
  items: readonly ReadableItem[]
  fileCount: number
  /** Unreadable items, which cannot be shared. */
  skipped: number
}

const isShareable = (item: FileItem): item is ReadableItem =>
  item.readable && (item.kind === 'folder' || item.node.content !== null)

export const canShare = (items: readonly FileItem[]) => items.length > 0 && items.every(isShareable)

/** Finds everything in the selected folders, because a share names each item with its key. */
export async function collectItems(selected: readonly FileItem[], signal?: AbortSignal): Promise<ShareSelection> {
  const items: ReadableItem[] = []
  let fileCount = 0
  let skipped = 0
  const visit = ({ item, children }: TreeNode) => {
    if (!isShareable(item)) {
      skipped++
      return
    }
    items.push(item)
    if (item.kind === 'file') fileCount++
    children.forEach(visit)
  }
  for (const item of await withoutNested(selected)) visit(await loadTree(item, signal))
  if (fileCount === 0) throw new AccountError(t('sharing.noFiles'))
  if (items.length > MAX_ITEMS) throw new AccountError(t('sharing.tooManyItems', { max: MAX_ITEMS, total: items.length }))
  return { items, fileCount, skipped }
}
