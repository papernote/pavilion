import { useCallback, useState } from 'react'
import type { Sort, SortKey } from './sort'

const KEY = 'pavilion-files-sort'
const keys: readonly SortKey[] = ['name', 'modified', 'size', 'type']

function read(): Sort {
  try {
    const [stored, direction] = localStorage.getItem(KEY)?.split(':') ?? []
    const key = keys.find((candidate) => candidate === stored)
    if (key) return { key, direction: direction === 'desc' ? 'desc' : 'asc' }
  } catch {
    // Without storage the default applies.
  }
  return { key: 'name', direction: 'asc' }
}

export function useStoredSort() {
  const [sort, setSort] = useState(read)
  const update = useCallback((next: Sort) => {
    setSort(next)
    try {
      localStorage.setItem(KEY, `${next.key}:${next.direction}`)
    } catch {
      // The choice then lasts for this visit.
    }
  }, [])
  return [sort, update] as const
}
