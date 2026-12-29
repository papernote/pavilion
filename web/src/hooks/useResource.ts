import { useCallback, useEffect, useState } from 'react'
import { describeError } from '@/services/auth/errors'

interface ResourceState<T> {
  data: T | null
  error: string | null
}

/** Loads data and optionally repeats it while the page is visible; the loader must be a stable function. */
export function useResource<T>(load: (signal: AbortSignal) => Promise<T>, pollInterval?: number) {
  const [state, setState] = useState<ResourceState<T>>({ data: null, error: null })
  const [version, setVersion] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    const update = () => {
      load(signal).then(
        (data) => {
          if (!signal.aborted) setState({ data, error: null })
        },
        (error: unknown) => {
          if (!signal.aborted) setState(({ data }) => ({ data, error: describeError(error) }))
        },
      )
    }
    update()
    const timer =
      pollInterval &&
      setInterval(() => {
        if (!document.hidden) update()
      }, pollInterval)
    return () => {
      controller.abort()
      clearInterval(timer)
    }
  }, [load, pollInterval, version])

  const reload = useCallback(() => setVersion((current) => current + 1), [])
  return { ...state, reload }
}
