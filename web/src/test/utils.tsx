import { render } from '@testing-library/react'
import type { ReactElement } from 'react'
import { createMemoryRouter, type InitialEntry } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import { vi } from 'vitest'
import { routes } from '@/app/routes'
import { SessionContext, type SessionContextValue, type SessionState, type SessionUser } from '@/app/session'
import { NotificationProvider } from '@/components/common/NotificationProvider'
import { createAccountKey, generateVaultKey } from '@/services/crypto'
import { setVault } from '@/services/vault/session'
import { AppThemeProvider } from '@/theme/AppThemeProvider'

export function setViewport(size: 'desktop' | 'mobile', systemDark = false) {
  const width = size === 'mobile' ? 375 : 1440
  window.matchMedia = (query) => {
    const maxWidth = /max-width:\s*([\d.]+)px/.exec(query)?.[1]
    const matches = maxWidth ? width <= Number(maxWidth) : query.includes('prefers-color-scheme: dark') && systemDark
    return Object.assign(new EventTarget(), {
      matches,
      media: query,
      onchange: null,
      addListener: () => undefined,
      removeListener: () => undefined,
    }) as MediaQueryList
  }
}

export function testUser(overrides: Partial<SessionUser> = {}): SessionUser {
  return { id: 'a'.repeat(32), username: 'ada', role: 'user', quota_bytes: 0, used_bytes: 0, trash_days: 30, trash_never_allowed: true, deletion: null, ...overrides }
}

const vaultKey = generateVaultKey()
const { account } = await createAccountKey(vaultKey, testUser().id)

/** Opens a vault with real keys, which setup.ts closes after each test. */
export function openTestVault(userId = testUser().id) {
  setVault({ userId, vaultKey, vaultVersion: 1, accountKeyPair: account, accountPublicKey: account.publicKey })
}

export function sessionValue(
  state: SessionState = { status: 'authenticated', user: testUser() },
  actions: Partial<SessionContextValue> = {},
): SessionContextValue {
  return {
    state,
    openSession: vi.fn(() => Promise.resolve()),
    refresh: vi.fn(() => Promise.resolve()),
    signOut: vi.fn(() => Promise.resolve()),
    unlockWithPassword: vi.fn(() => Promise.resolve()),
    ...actions,
  }
}

export const wrapUi = (ui: ReactElement) => (
  <AppThemeProvider>
    <NotificationProvider>{ui}</NotificationProvider>
  </AppThemeProvider>
)

export const renderUi = (ui: ReactElement) => render(wrapUi(ui))

export function renderApp(path: InitialEntry, state?: SessionState) {
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  const session = sessionValue(state)
  if (session.state.status === 'authenticated') openTestVault(session.state.user.id)
  renderUi(
    <SessionContext value={session}>
      <RouterProvider router={router} />
    </SessionContext>,
  )
  return { router, ...session }
}
