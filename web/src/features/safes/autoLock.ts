import { safeSessions } from './safeSession'

export const autoLock = { idleTime: 5 * 60_000, checkInterval: 5000 }

/** Playing media counts as use, because watching a video needs no input. */
const ACTIVITY = ['pointerdown', 'pointermove', 'keydown', 'wheel', 'touchstart', 'timeupdate'] as const

/** Locks open vaults without activity; clocks are compared because timers stop while a computer sleeps. */
export function startAutoLock(onLocked: () => void = () => undefined): () => void {
  let last = Date.now()
  let timer: ReturnType<typeof setInterval> | undefined

  const isOverdue = () => Date.now() - last >= autoLock.idleTime
  const check = () => {
    if (!safeSessions.hasOpen() || !isOverdue()) return
    safeSessions.lockAll()
    onLocked()
  }
  const touch = () => {
    check()
    last = Date.now()
  }
  const follow = () => {
    if (safeSessions.hasOpen()) {
      if (timer) return
      last = Date.now()
      timer = setInterval(check, autoLock.checkInterval)
    } else {
      clearInterval(timer)
      timer = undefined
    }
  }

  // Media events do not bubble, so everything is observed while it goes down the tree.
  ACTIVITY.forEach((name) => window.addEventListener(name, touch, { capture: true, passive: true }))
  document.addEventListener('visibilitychange', check)
  const stop = safeSessions.subscribe(follow)
  follow()
  return () => {
    ACTIVITY.forEach((name) => window.removeEventListener(name, touch, { capture: true }))
    document.removeEventListener('visibilitychange', check)
    clearInterval(timer)
    stop()
  }
}
