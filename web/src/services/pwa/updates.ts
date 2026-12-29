import { useEffect, useSyncExternalStore } from 'react'

const CHECK_INTERVAL = 15 * 60 * 1000

interface UpdateState {
  available: boolean
  /** Something is in progress that a reload would lose. */
  held: boolean
}

let state: UpdateState = { available: false, held: false }
let holds = 0
let lastCheck = Date.now()
let registration: ServiceWorkerRegistration | null = null
const listeners = new Set<() => void>()

function setState(change: Partial<UpdateState>) {
  const next = { ...state, ...change }
  if (next.available === state.available && next.held === state.held) return
  state = next
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export const getUpdateState = () => state
export const useUpdateState = () => useSyncExternalStore(subscribe, getUpdateState)

/** Keeps the user from reloading into a new version until the returned function is called. */
export function holdUpdates(): () => void {
  holds++
  setState({ held: true })
  let released = false
  return () => {
    if (released) return
    released = true
    holds--
    setState({ held: holds > 0 })
  }
}

export function useHoldUpdates(active: boolean) {
  useEffect(() => (active ? holdUpdates() : undefined), [active])
}

const ENTRY = 'script[type="module"][src]'

const entryOf = (page: Document) => page.querySelector(ENTRY)?.getAttribute('src') ?? null

/** The hashed name of the entry script changes with every version. */
async function readServerEntry(): Promise<string | null> {
  const response = await fetch('/', { cache: 'no-store', credentials: 'omit', headers: { Accept: 'text/html' } })
  if (!response.ok) return null
  return entryOf(new DOMParser().parseFromString(await response.text(), 'text/html'))
}

export async function checkForUpdate(): Promise<void> {
  lastCheck = Date.now()
  const [entry] = await Promise.all([readServerEntry(), registration?.update()])
  if (entry !== null && entry !== entryOf(document)) setState({ available: true })
}

const checkQuietly = () => void checkForUpdate().catch(() => undefined)

async function registerServiceWorker() {
  registration = await navigator.serviceWorker.register('/sw.js', { updateViaCache: 'none' })
}

export function startUpdates(): void {
  // A failed import usually means that the server no longer has the files of this version.
  window.addEventListener('vite:preloadError', checkQuietly)
  // A page that opened without a connection may be an older, stored version.
  window.addEventListener('online', checkQuietly)
  checkQuietly()
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && Date.now() - lastCheck > CHECK_INTERVAL) checkQuietly()
  })
  setInterval(() => {
    if (!document.hidden) checkQuietly()
  }, CHECK_INTERVAL)
  // Visitors of public links only read one file and get no installed worker.
  if (import.meta.env.PROD && 'serviceWorker' in navigator && !window.location.pathname.startsWith('/s/')) {
    // Browsers refuse this for example with an untrusted certificate; Pavilion works without it.
    registerServiceWorker().catch(() => undefined)
  }
}
