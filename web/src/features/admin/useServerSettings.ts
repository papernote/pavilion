import { useCallback, useState } from 'react'
import { useResource } from '@/hooks/useResource'
import { api } from '@/services/api/client'
import type { ServerSettings } from '@/services/api/types'

const loadSettings = (signal: AbortSignal) => api.get<ServerSettings>('/admin/settings', { signal })

/** Sends only the changed fields, so two administrators do not overwrite each other. */
export function useServerSettings() {
  const { data, error, reload } = useResource(loadSettings)
  const [saved, setSaved] = useState<ServerSettings | null>(null)
  const update = useCallback(async (change: Partial<ServerSettings>) => {
    setSaved(await api.patch<ServerSettings>('/admin/settings', change))
  }, [])
  return { settings: saved ?? data, error, reload, update }
}
