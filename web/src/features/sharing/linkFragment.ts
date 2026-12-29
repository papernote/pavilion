import { useCallback, useSyncExternalStore } from 'react'

const fragments = new Map<string, string>()

/** Moves the secret of a public link out of the address bar and the history, into memory only. */
export function captureLinkFragment(): void {
  const { pathname, search, hash } = window.location
  const id = /^\/s\/([^/]+)\/?$/i.exec(pathname)?.[1]
  if (id === undefined || hash === '') return
  fragments.set(id, hash.slice(1))
  window.history.replaceState(window.history.state, '', pathname + search)
}

/** Null when this tab did not open the link together with its secret, for example after a reload. */
export function useLinkFragment(id: string): string | null {
  const subscribe = useCallback((listener: () => void) => {
    const update = () => {
      captureLinkFragment()
      listener()
    }
    update()
    // Pasting another secret for the same file changes the page without a reload.
    window.addEventListener('hashchange', update)
    return () => window.removeEventListener('hashchange', update)
  }, [])
  return useSyncExternalStore(subscribe, () => fragments.get(id) ?? null)
}

// Runs on import, so main.tsx can remove the secret before the router reads the address.
captureLinkFragment()
