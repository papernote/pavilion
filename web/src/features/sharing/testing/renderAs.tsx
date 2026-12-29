import { createMemoryRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import { routes } from '@/app/routes'
import { SessionContext } from '@/app/session'
import type { Role } from '@/services/api/types'
import { setVault } from '@/services/vault/session'
import { renderUi, sessionValue, testUser } from '@/test/utils'
import type { Account } from './fakeShareServer'

/** Opens the application signed in with the keys of this account, or signed out. */
export function renderAs(account: Account | null, path: string, role: Role = 'user') {
  setVault(account?.vault ?? null)
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  const session = sessionValue(
    account
      ? { status: 'authenticated', user: testUser({ id: account.id, username: account.username, role }) }
      : { status: 'unauthenticated' },
  )
  const view = renderUi(
    <SessionContext value={session}>
      <RouterProvider router={router} />
    </SessionContext>,
  )
  return { ...session, ...view, router }
}
