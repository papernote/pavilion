import { useSyncExternalStore } from 'react'

let files: readonly File[] = []
const listeners = new Set<() => void>()

function setFiles(next: readonly File[]) {
  files = next
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export const clearSharedFiles = () => setFiles([])

/** Files from the share menu of the device that still need a folder. */
export const useSharedFiles = () => useSyncExternalStore(subscribe, () => files)

/** The service worker opens the page with this address and holds the files until they are requested. */
export function captureSharedFiles(): void {
  const { pathname, search } = window.location
  if (search !== '?shared' || !('serviceWorker' in navigator)) return
  window.history.replaceState(window.history.state, '', pathname)
  const { serviceWorker } = navigator
  serviceWorker.addEventListener('message', ({ data }: MessageEvent<{ sharedFiles?: File[] } | null>) => {
    if (data?.sharedFiles) setFiles(data.sharedFiles)
  })
  serviceWorker.startMessages()
  serviceWorker.controller?.postMessage('share-ready')
}

// Runs on import, so that the files wait in memory while the user signs in.
captureSharedFiles()
