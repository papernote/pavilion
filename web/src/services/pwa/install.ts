import { useSyncExternalStore } from 'react'

/** Chromium only, so TypeScript does not know it. */
interface InstallPromptEvent extends Event {
  prompt: () => Promise<unknown>
}

export type InstallSupport = 'installed' | 'prompt' | 'ios' | 'none'

let promptEvent: InstallPromptEvent | null = null
const listeners = new Set<() => void>()

function setPrompt(event: InstallPromptEvent | null) {
  promptEvent = event
  listeners.forEach((listener) => listener())
}

/** Must run at start, because the browser offers the event only once. */
export function captureInstallPrompt(): void {
  window.addEventListener('beforeinstallprompt', (event) => {
    event.preventDefault()
    setPrompt(event as InstallPromptEvent)
  })
  window.addEventListener('appinstalled', () => setPrompt(null))
}

const isStandalone = () =>
  window.matchMedia('(display-mode: standalone)').matches ||
  (navigator as Navigator & { standalone?: boolean }).standalone === true

// iPads identify themselves as Macs, which have no touch screen.
const isIos = () =>
  /iPhone|iPad|iPod/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)

function getSupport(): InstallSupport {
  if (isStandalone()) return 'installed'
  if (promptEvent) return 'prompt'
  return isIos() ? 'ios' : 'none'
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export const useInstallSupport = () => useSyncExternalStore(subscribe, getSupport)

export async function promptInstall(): Promise<void> {
  const event = promptEvent
  // The browser accepts only one prompt per event.
  setPrompt(null)
  await event?.prompt()
}
