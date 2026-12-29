import { useCallback, useLayoutEffect, useRef } from 'react'

/** Keeps its identity between renders and calls the latest version, so memoized children do not render again. */
export function useStableCallback<Args extends unknown[], Result>(callback: (...args: Args) => Result) {
  const latest = useRef(callback)
  useLayoutEffect(() => {
    latest.current = callback
  })
  return useCallback((...args: Args) => latest.current(...args), [])
}
