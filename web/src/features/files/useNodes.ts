import { useCallback, useMemo, useSyncExternalStore } from 'react'
import { nodeStore, queryKey, type NodeQuery } from './nodeStore'

const subscribeToNothing = () => () => undefined

/** Pass null to load nothing. */
export function useNodes(query: NodeQuery | null) {
  const key = query && queryKey(query)
  // Queries are compared by key, so callers may pass a new object on every render.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const stable = useMemo(() => query, [key])
  const subscribe = useCallback(
    (listener: () => void) => (stable ? nodeStore.subscribe(stable, listener) : subscribeToNothing()),
    [stable],
  )
  const state = useSyncExternalStore(subscribe, () => (stable ? nodeStore.getState(stable) : null))
  const reload = useCallback(() => {
    if (stable) nodeStore.reload(stable)
  }, [stable])
  return { state, reload }
}
