import { type ReactNode, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import { SessionContext } from './session'
import { SessionController } from './sessionController'

export function SessionProvider({ children }: { children: ReactNode }) {
  const [controller] = useState(() => new SessionController())
  const state = useSyncExternalStore(controller.subscribe, controller.getState)
  useEffect(() => controller.start(), [controller])
  const value = useMemo(() => {
    const { openSession, refresh, signOut, unlockWithPassword } = controller
    return { state, openSession, refresh, signOut, unlockWithPassword }
  }, [controller, state])
  return <SessionContext value={value}>{children}</SessionContext>
}
