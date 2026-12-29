import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createMemoryRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import { beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { routes } from '@/app/routes'
import { SessionProvider } from '@/app/SessionProvider'
import type { RegisterRequest } from '@/services/api/types'
import { prepareRegistration, register } from '@/services/auth/registration'
import { FakeServer, TOTP_CODE } from '@/test/fakeServer'
import { renderApp, renderUi, testUser } from '@/test/utils'
import { RecoveryKeyStep } from './RecoveryKeyStep'

const KEY = 'AAAA-BBBB-CCCC-DDDD-EEEE-FFFF-GGGG-HHHH'
const PASSWORD = 'correct horse battery'

async function enterGroups(recoveryKey: string, wrong = false) {
  await userEvent.click(screen.getByRole('button', { name: 'I saved it' }))
  for (const field of screen.getAllByRole('textbox', { name: /^Group/ })) {
    const label = /Group (\d)/.exec((field as HTMLInputElement).labels?.[0]?.textContent ?? '')?.[1]
    const group = recoveryKey.split('-')[Number(label) - 1] ?? ''
    await userEvent.clear(field)
    await userEvent.type(field, wrong ? 'ZZZZ' : group.toLowerCase())
  }
}

describe('recovery key confirmation', () => {
  it('continues only after the requested groups were typed correctly', async () => {
    const onConfirmed = vi.fn()
    renderUi(<RecoveryKeyStep recoveryKey={KEY} confirmLabel="Finish" onConfirmed={onConfirmed} />)
    expect(screen.queryByRole('button', { name: 'Finish' })).not.toBeInTheDocument()
    await enterGroups(KEY, true)
    expect(screen.queryByText(KEY)).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Finish' }))
    expect(screen.getByRole('alert')).toHaveTextContent('does not match')
    expect(onConfirmed).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Show the key again' }))
    expect(screen.getByText(KEY)).toBeVisible()
    await enterGroups(KEY)
    await userEvent.click(screen.getByRole('button', { name: 'Finish' }))
    expect(onConfirmed).toHaveBeenCalledOnce()
  })
})

describe('first start', () => {
  let server: FakeServer

  beforeEach(() => {
    server = new FakeServer().install()
  })

  const start = (path: string) => {
    const router = createMemoryRouter(routes, { initialEntries: [path] })
    renderUi(
      <SessionProvider>
        <RouterProvider router={router} />
      </SessionProvider>,
    )
    return router
  }

  const fill = async (username: string) => {
    await userEvent.type(await screen.findByLabelText(/^Setup token/), 'token')
    await userEvent.type(screen.getByLabelText(/^Username/), username)
    await userEvent.type(screen.getByLabelText(/^Password/), PASSWORD)
    await userEvent.type(screen.getByLabelText(/^Repeat password/), PASSWORD)
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    const group = await screen.findByRole('group', { name: 'Recovery key' })
    return group.querySelector('code')?.textContent ?? ''
  }

  it('goes to setup, sends nothing before the confirmation and survives a lost answer', async () => {
    const router = start('/files')
    const recoveryKey = await fill('ada')
    expect(router.state.location.pathname).toBe('/setup')
    expect(recoveryKey).toMatch(/^([A-Z2-7]{4}-){7}[A-Z2-7]{4}$/)
    expect(server.sent('/auth/register')).toBeUndefined()
    expect(server.currentBrowser().database.stores.get('devices')?.rows).toHaveLength(1)

    await enterGroups(recoveryKey)
    server.loseAnswerTo = '/auth/register'
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText(/Keep your password and your recovery key/)).toBeVisible()
    expect(server.sent('/auth/register')).toMatchObject({ username: 'ada', setup_token: 'token' })
    await userEvent.click(screen.getByRole('button', { name: 'Check again' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'My Files' })).toBeVisible()
    expect(server.users.size).toBe(1)
  })

  it('registers through an invite link and keeps the keys when the code was wrong', async () => {
    server.status = { initialized: true, registration_open: false, version: 'test' }
    server.invites.add('good-code')
    window.history.replaceState(null, '', '/register#old-code')
    onTestFinished(() => {
      window.history.replaceState(null, '', '/')
    })
    start('/register')
    const code = await screen.findByLabelText(/^Invite code/)
    expect(code).toHaveValue('old-code')
    await userEvent.type(screen.getByLabelText(/^Username/), 'bob')
    await userEvent.type(screen.getByLabelText(/^Password/), PASSWORD)
    await userEvent.type(screen.getByLabelText(/^Repeat password/), PASSWORD)
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    const group = await screen.findByRole('group', { name: 'Recovery key' })
    await enterGroups(group.querySelector('code')?.textContent ?? '')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText('The invite is not valid or has expired.')).toBeVisible()
    expect(server.users.size).toBe(0)
    const refused = server.sent('/auth/register') as RegisterRequest

    await userEvent.clear(screen.getByLabelText(/^Invite code/))
    await userEvent.type(screen.getByLabelText(/^Invite code/), 'good-code')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'My Files' })).toBeVisible()
    expect(server.sent('/auth/register')).toEqual({ ...refused, invite: 'good-code' })
    expect(server.sent('/auth/register')).not.toHaveProperty('setup_token')
    expect(server.invites.size).toBe(0)
  })

  it('checks the form before creating keys', async () => {
    start('/setup')
    await userEvent.type(await screen.findByLabelText(/^Username/), 'A b')
    await userEvent.type(screen.getByLabelText(/^Password/), 'short')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(screen.getByLabelText(/^Setup token/)).toBeInvalid()
    expect(screen.getByLabelText(/^Username/)).toBeInvalid()
    await userEvent.type(screen.getByLabelText(/^Setup token/), 'x')
    await userEvent.clear(screen.getByLabelText(/^Username/))
    await userEvent.type(screen.getByLabelText(/^Username/), 'ada')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(screen.getByLabelText(/^Password/)).toBeInvalid()
    expect(screen.queryByRole('group', { name: 'Recovery key' })).not.toBeInTheDocument()
  })
})

describe('two-factor sign-in', () => {
  it('is turned on in the settings, asked for at the sign-in and turned off again', async () => {
    const server = new FakeServer().install()
    const controller = await server.open()
    const prepared = await prepareRegistration(PASSWORD)
    await controller.openSession(await register(prepared, { username: 'ada' }))
    const show = (path: string) => {
      const router = createMemoryRouter(routes, { initialEntries: [path] })
      return renderUi(
        <SessionProvider>
          <RouterProvider router={router} />
        </SessionProvider>,
      )
    }

    const { unmount } = show('/settings/security')
    await userEvent.click(await screen.findByRole('button', { name: 'Turn on two-factor sign-in' }))
    let dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByRole('img', { name: 'QR code for your authenticator app' })).toBeVisible()
    const secret = dialog.getByRole('group', { name: 'Secret' }).querySelector('code')?.textContent
    expect(secret).toMatch(/^[A-Z2-7]{32}$/)
    await userEvent.type(dialog.getByLabelText(/6-digit code/), '12 34 5')
    await userEvent.type(dialog.getByLabelText(/Current password/), PASSWORD)
    expect(dialog.getByRole('button', { name: 'Turn on' })).toBeDisabled()
    await userEvent.type(dialog.getByLabelText(/6-digit code/), '6')
    await userEvent.click(dialog.getByRole('button', { name: 'Turn on' }))
    expect(await screen.findByRole('button', { name: 'Turn off two-factor sign-in' })).toBeVisible()

    unmount()
    server.sessions.clear()
    show('/settings/security')
    await userEvent.type(await screen.findByLabelText(/^Username/), 'ada')
    await userEvent.type(screen.getByLabelText(/^Password/), PASSWORD)
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('heading', { name: 'Enter your code' })).toBeVisible()
    await userEvent.type(screen.getByLabelText(/6-digit code/), '000000')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The code is not correct')
    await userEvent.type(screen.getByLabelText(/6-digit code/), TOTP_CODE)
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Turn off two-factor sign-in' }))
    dialog = within(await screen.findByRole('dialog'))
    await userEvent.type(dialog.getByLabelText(/Current password/), PASSWORD)
    await userEvent.click(dialog.getByRole('button', { name: 'Turn off' }))
    expect(await screen.findByRole('button', { name: 'Turn on two-factor sign-in' })).toBeVisible()
  })
})

describe('locked page', () => {
  it('unlocks with the password', async () => {
    const { unlockWithPassword } = renderApp('/files', { status: 'locked', user: testUser(), reason: 'password' })
    await userEvent.type(await screen.findByLabelText(/^Password/), PASSWORD)
    expect(screen.queryByRole('navigation')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Unlock' }))
    expect(unlockWithPassword).toHaveBeenCalledExactlyOnceWith(PASSWORD)
  })

  it('offers no way around a changed account key', async () => {
    renderApp('/files', { status: 'locked', user: testUser(), reason: 'key-changed' })
    expect(await screen.findByRole('heading', { name: 'The account key has changed' })).toBeVisible()
    const actions = screen.getAllByRole('button').map((button) => button.textContent)
    expect(actions.filter(Boolean)).toEqual(['Try again', 'Sign out'])
    await waitFor(() => expect(screen.queryByRole('navigation')).not.toBeInTheDocument())
  })
})
