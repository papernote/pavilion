import { useSyncExternalStore } from 'react'
import { paths } from '@/app/paths'

let invite = ''

function decode(text: string): string {
  try {
    return decodeURIComponent(text)
  } catch {
    return text
  }
}

/** Moves the code of an invite link out of the address bar and the history, into memory only. */
export function captureInvite(): void {
  const { pathname, search, hash } = window.location
  if (pathname.replace(/\/$/, '') !== paths.register || hash.length < 2) return
  invite = decode(hash.slice(1))
  window.history.replaceState(window.history.state, '', pathname + search)
}

function subscribe(listener: () => void) {
  const update = () => {
    captureInvite()
    listener()
  }
  update()
  // Opening another invite link in the same tab changes the page without a reload.
  window.addEventListener('hashchange', update)
  return () => window.removeEventListener('hashchange', update)
}

export const useInvite = () => useSyncExternalStore(subscribe, () => invite)

// Runs on import, so main.tsx can remove the code before the router reads the address.
captureInvite()
