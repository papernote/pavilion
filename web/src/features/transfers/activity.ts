import { useEffect, useSyncExternalStore } from 'react'

let active = 0
const listeners = new Set<() => void>()

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

function setActive(count: number) {
  if (count === active) return
  active = count
  listeners.forEach((listener) => listener())
}

/** Unfinished transfers; kept apart so pages outside the vault do not load the queues. */
export const useActiveTransfers = () => useSyncExternalStore(subscribe, () => active)

export function useReportTransfers(count: number) {
  useEffect(() => {
    setActive(count)
    return () => setActive(0)
  }, [count])
}
