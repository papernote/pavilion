import type { FileItem } from './item'
import { fileType } from './fileType'

export type SortKey = 'name' | 'modified' | 'size' | 'type' | 'activity' | 'trashed'

export interface Sort {
  key: SortKey
  direction: 'asc' | 'desc'
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

type Comparator = (a: FileItem, b: FileItem) => number

const compareNames = (a: FileItem, b: FileItem) =>
  Number(b.readable) - Number(a.readable) || collator.compare(a.label, b.label)

const comparators: Record<Exclude<SortKey, 'type'>, Comparator> = {
  name: () => 0,
  modified: (a, b) => a.modified - b.modified,
  size: (a, b) => (a.size ?? -1) - (b.size ?? -1),
  activity: (a, b) => a.node.updated_at - b.node.updated_at,
  trashed: (a, b) => (a.node.trashed_at ?? 0) - (b.node.trashed_at ?? 0),
}

/** Ranks the few different labels once, because looking them up for every comparison is slow. */
function compareTypes(items: readonly FileItem[]): Comparator {
  const labels = new Map(items.map((item) => [item.id, fileType(item).label]))
  const ranks = new Map(Array.from(new Set(labels.values())).sort(collator.compare).map((label, rank) => [label, rank]))
  const rankOf = ({ id }: FileItem) => ranks.get(labels.get(id) ?? '') ?? 0
  return (a, b) => rankOf(a) - rankOf(b)
}

const mixesFolders = (key: SortKey) => key === 'activity' || key === 'trashed'

/** Folders come first except in time ordered lists; equal items are ordered by name, then ID. */
export function sortItems(items: readonly FileItem[], { key, direction }: Sort): FileItem[] {
  const sign = direction === 'asc' ? 1 : -1
  const compare = key === 'type' ? compareTypes(items) : comparators[key]
  return items.toSorted((a, b) => {
    if (!mixesFolders(key) && a.kind !== b.kind) return a.kind === 'folder' ? -1 : 1
    const byName = compareNames(a, b)
    if (key === 'name') return sign * byName || (a.id < b.id ? -1 : 1)
    return sign * compare(a, b) || byName || (a.id < b.id ? -1 : 1)
  })
}

export function searchItems(items: readonly FileItem[], text: string): FileItem[] {
  const words = text.normalize('NFC').toLowerCase().split(/\s+/).filter(Boolean)
  return items.filter((item) => {
    if (!item.readable) return false
    const name = item.meta.name.normalize('NFC').toLowerCase()
    return words.every((word) => name.includes(word))
  })
}
