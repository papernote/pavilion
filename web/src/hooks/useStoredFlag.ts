import { useCallback, useState } from 'react'

function read(key: string, fallback: boolean) {
  try {
    const value = localStorage.getItem(key)
    return value === null ? fallback : value === 'true'
  } catch {
    return fallback
  }
}

export function useStoredFlag(key: string, fallback = false) {
  const [value, setValue] = useState(() => read(key, fallback))
  const update = useCallback(
    (next: boolean) => {
      setValue(next)
      try {
        localStorage.setItem(key, String(next))
      } catch {
        // Storage can be unavailable in private windows; the choice then lasts for this visit.
      }
    },
    [key],
  )
  return [value, update] as const
}
