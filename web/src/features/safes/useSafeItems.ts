import { useEffect, useMemo, useSyncExternalStore } from 'react'
import type { FileItem } from '@/features/files/item'
import { toVaultItem } from './safeFiles'
import { type SafeList, safeSessions, useSafeList } from './safeSession'

/** The vaults of the account as entries for My Files. */
export function useSafeItems(): { status: SafeList['status']; items: readonly FileItem[] } {
  const { status, safes } = useSafeList()
  const openIds = useSyncExternalStore(safeSessions.subscribe, safeSessions.openIds)
  useEffect(() => void safeSessions.reload(), [])
  const items = useMemo(() => {
    const open = new Set(openIds.split(','))
    return safes.map((safe) => toVaultItem(safe, open.has(safe.id)))
  }, [safes, openIds])
  return { status, items }
}
