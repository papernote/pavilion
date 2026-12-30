import { useEffect } from 'react'
import { nodeStore } from '@/features/files/nodeStore'

/** Missing in the types of TypeScript, because only Chromium has it. */
interface SyncRegistration extends ServiceWorkerRegistration {
  sync: { register: (tag: string) => Promise<void> }
}

/** False in Safari and Firefox, and on the first visit until the service worker runs. */
export const canUploadInBackground = () =>
  'SyncManager' in window && 'serviceWorker' in navigator && navigator.serviceWorker.controller !== null

/** Lets the service worker send all staged uploads; false when the browser or the user does not allow it. */
export async function requestBackgroundUploads(): Promise<boolean> {
  if (!canUploadInBackground()) return false
  try {
    const registration = (await navigator.serviceWorker.ready) as SyncRegistration
    await registration.sync.register('uploads')
    return true
  } catch {
    return false
  }
}

/** Hands staged uploads over when the user leaves, and shows the files that arrived without the page. */
export function useBackgroundUploads(hasStaged: boolean, refresh: () => Promise<void>) {
  useEffect(() => {
    if (!hasStaged) return
    const leave = () => void requestBackgroundUploads()
    const hide = () => {
      if (document.hidden) leave()
    }
    document.addEventListener('visibilitychange', hide)
    window.addEventListener('pagehide', leave)
    return () => {
      document.removeEventListener('visibilitychange', hide)
      window.removeEventListener('pagehide', leave)
    }
  }, [hasStaged])

  useEffect(() => {
    if (!('serviceWorker' in navigator)) return
    const { serviceWorker } = navigator
    const update = ({ data }: MessageEvent) => {
      if (data !== 'uploads-finished') return
      nodeStore.invalidate()
      void refresh().catch(() => undefined)
    }
    serviceWorker.addEventListener('message', update)
    return () => serviceWorker.removeEventListener('message', update)
  }, [refresh])
}
