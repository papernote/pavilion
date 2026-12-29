import { useCallback, useState } from 'react'
import type { ApiErrorCode } from '@/services/api/client'
import { describeError } from '@/services/auth/errors'

/** Tracks one user-started action; the messages replace the default text per error code. */
export function useAction() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const run = useCallback(
    async (work: () => Promise<void>, messages?: Partial<Record<ApiErrorCode, string>>): Promise<boolean> => {
      setBusy(true)
      setError(null)
      try {
        await work()
        return true
      } catch (cause) {
        setError(describeError(cause, messages))
        return false
      } finally {
        setBusy(false)
      }
    },
    [],
  )
  return { busy, error, setError, run }
}
