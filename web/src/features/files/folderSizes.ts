import { useCallback, useEffect } from 'react'
import { useResource } from '@/hooks/useResource'
import { api } from '@/services/api/client'
import type { FolderSizesResponse } from '@/services/api/types'
import { onVaultChange, peekVault } from '@/services/vault/session'
import { withRetry } from '@/utils/retry'
import type { FileItem } from './item'
import { nodeStore, type NodeQuery, queryKey } from './nodeStore'

export type FolderSizes = ReadonlyMap<string, number>

/** Keeps an upload of many files from starting a request for each of them. */
const SETTLE_TIME = 300

const none: FolderSizes = new Map()

/** The last sizes of each list, shown when the user comes back until newer ones arrive. */
const known = new Map<string, FolderSizes>()
let owner: string | undefined

onVaultChange(() => {
  const userId = peekVault()?.userId
  if (userId !== owner) known.clear()
  owner = userId
})

/** Sizes of the folders in a list, updated when files change; empty until they are known. Null keeps the last ones. */
export function useFolderSizes(query: NodeQuery | null): FolderSizes {
  const parent = query?.type === 'folder' ? (query.parentId ?? 'root') : undefined
  const view = query?.type === 'view' && (query.view === 'starred' || query.view === 'trash') ? query.view : undefined
  const key = query ? queryKey(query) : ''
  const load = useCallback(
    async (signal: AbortSignal): Promise<FolderSizes> => {
      if (!parent && !view) return new Promise(() => undefined)
      const request = () => api.get<FolderSizesResponse>('/nodes/sizes', { query: { parent, view }, signal })
      const { sizes } = await withRetry(request, { signal, attempts: 1, patient: true })
      const loaded = new Map(sizes.map(({ id, size }) => [id, size]))
      if (!signal.aborted) known.set(key, loaded)
      return loaded
    },
    [parent, view, key],
  )
  const { data, reload } = useResource(load)
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const stop = nodeStore.watch(() => {
      clearTimeout(timer)
      timer = setTimeout(reload, SETTLE_TIME)
    })
    return () => {
      stop()
      clearTimeout(timer)
    }
  }, [reload])
  return data ?? known.get(key) ?? none
}

/** The same sizes from a complete list of all files, which needs no request. */
export function sumFolderSizes(all: readonly FileItem[]): FolderSizes {
  const folders = new Map(all.filter((item) => item.kind === 'folder').map((item) => [item.id, item]))
  const sizes = new Map(Array.from(folders.keys(), (id) => [id, 0]))
  for (const file of all) {
    if (file.size === null) continue
    const seen = new Set<string>()
    for (let id = file.parentId; id !== null && !seen.has(id); id = folders.get(id)?.parentId ?? null) {
      seen.add(id)
      sizes.set(id, (sizes.get(id) ?? 0) + file.size)
    }
  }
  return sizes
}
