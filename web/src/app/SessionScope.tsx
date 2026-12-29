import { use } from 'react'
import { Outlet } from 'react-router'
import { SessionContext } from './session'
import { SessionProvider } from './SessionProvider'

/** Keeps the session and the vault out of public pages, which show files of strangers. */
export function SessionScope() {
  const provided = use(SessionContext)
  if (provided) return <Outlet />
  return (
    <SessionProvider>
      <Outlet />
    </SessionProvider>
  )
}
