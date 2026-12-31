import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createAccount, FakeShareServer } from '@/features/sharing/testing/fakeShareServer'
import { renderAs } from '@/features/sharing/testing/renderAs'
import type { AdminUser } from '@/services/api/types'
import { WrongPasswordError } from '@/services/auth/errors'
import { parseGigabytes, parseWhole, toGigabytes } from './sizes'
import { fillDays } from './usageDays'

vi.mock('@/services/auth/credentials', async (original) => ({
  ...(await original()),
  confirmPassword: (password: string) => (password === 'right password' ? Promise.resolve('auth-key') : Promise.reject(new WrongPasswordError())),
}))

const ada = await createAccount('ada', 'a')
const find = { timeout: 10_000 }
let server: FakeShareServer

const user = (id: string, username: string, role: AdminUser['role']): AdminUser => ({
  id,
  username,
  role,
  quota_bytes: 0,
  used_bytes: 1024,
  disabled: false,
  created_at: 0,
  last_login_at: null,
  deletion: null,
})

beforeEach(() => {
  server = new FakeShareServer(ada).install()
  server.users = [user(ada.id, 'ada', 'admin'), user('b'.repeat(32), 'bob', 'user')]
})

const open = (section: string) => renderAs(ada, `/admin/${section}`, 'admin')

async function chooseUserAction(username: string, action: string) {
  await userEvent.click(await screen.findByRole('button', { name: `Actions for ${username}` }, find))
  await userEvent.click(await screen.findByRole('menuitem', { name: action }))
}

async function confirm(label: string) {
  const dialog = await screen.findByRole('alertdialog')
  await userEvent.click(within(dialog).getByRole('button', { name: label }))
  return dialog
}

describe('access', () => {
  it('keeps users out without asking the server', async () => {
    const { router } = renderAs(ada, '/admin/users', 'user')
    await waitFor(() => expect(router.state.location.pathname).toBe('/files'), find)
    expect(server.sent('GET', /\/admin\//)).toHaveLength(0)
  })
})

describe('users', () => {
  it('offers no way to remove the last enabled administrator', async () => {
    server.users.push({ ...user('c'.repeat(32), 'cleo', 'admin'), disabled: true })
    open('users')
    await userEvent.click(await screen.findByRole('button', { name: 'Actions for ada' }, find))
    expect(await screen.findByRole('menuitem', { name: 'Change storage limit' })).toBeVisible()
    expect(screen.queryByRole('menuitem', { name: 'Remove administrator rights' })).toBeNull()
    expect(screen.queryByRole('menuitem', { name: 'Disable account' })).toBeNull()
  })

  it('explains that the last administrator has to stay when the other one was removed meanwhile', async () => {
    const [first, second] = server.users as [AdminUser, AdminUser]
    server.users = [first, { ...second, role: 'admin' }]
    open('users')
    await chooseUserAction('ada', 'Remove administrator rights')
    server.users = [first, second]
    const dialog = await confirm('Remove rights')
    expect(dialog).toHaveTextContent('This is your own account')
    expect(await within(dialog).findByText(/This is the last enabled administrator/)).toBeVisible()
    expect(server.users[0]?.role).toBe('admin')
  })

  it('refreshes the session after a new limit of the own account', async () => {
    const { refresh } = open('users')
    await chooseUserAction('ada', 'Change storage limit')
    const field = await screen.findByRole('textbox', { name: 'Limit in GB' })
    await userEvent.clear(field)
    await userEvent.type(field, '20{Enter}')
    await waitFor(() => expect(refresh).toHaveBeenCalledOnce(), find)
  })

  it('disables an account only after a confirmation', async () => {
    open('users')
    await chooseUserAction('bob', 'Disable account')
    expect(server.sent('PATCH', /users/)).toHaveLength(0)
    await confirm('Disable account')
    expect(await screen.findByText('Disabled')).toBeVisible()
    expect(server.sent('PATCH', /users/)[0]?.body).toEqual({ disabled: true })
  })

  it('changes the storage limit', async () => {
    open('users')
    await chooseUserAction('bob', 'Change storage limit')
    const field = await screen.findByRole('textbox', { name: 'Limit in GB' })
    await userEvent.type(field, 'x')
    expect(field).toBeInvalid()
    await userEvent.clear(field)
    await userEvent.type(field, '1.5{Enter}')
    await waitFor(() => expect(server.users[1]?.quota_bytes).toBe(1.5 * 1024 ** 3))
  })

  it('shows the API usage of one user', async () => {
    open('users')
    await chooseUserAction('bob', 'Show API usage')
    const chart = await screen.findByRole('img', { name: 'Requests per day' })
    expect(within(chart).getByLabelText(/Requests: 7\. Denied: 3\.$/)).toBeInTheDocument()
    expect(server.sent('GET', `/admin/users/${'b'.repeat(32)}/api-usage`)).toHaveLength(1)
  })

  it('fills the days without requests', () => {
    const days = fillDays([{ day: '2026-03-01', requests: 4, denied: 1 }], Date.UTC(2026, 2, 2, 23))
    expect(days).toHaveLength(30)
    expect(days[0]?.day).toBe('2026-02-01')
    expect(days.slice(-2)).toEqual([
      { day: '2026-03-01', requests: 4, denied: 1 },
      { day: '2026-03-02', requests: 0, denied: 0 },
    ])
  })
})

describe('account deletion', () => {
  const bob = 'b'.repeat(32)
  const planned = (): AdminUser['deletion'] => ({ scheduled_by: 'cleo', scheduled_at: 0, due_at: Date.UTC(2030, 0, 15, 12) })

  it('is offered only for normal users who are not waiting for it already', async () => {
    server.users.push(user('c'.repeat(32), 'cleo', 'admin'), { ...user('d'.repeat(32), 'dan', 'user'), deletion: planned() })
    open('users')
    for (const [name, offered] of [['ada', false], ['bob', true], ['cleo', false], ['dan', false]] as const) {
      await userEvent.click(await screen.findByRole('button', { name: `Actions for ${name}` }, find))
      await screen.findByRole('menuitem', { name: 'Change storage limit' })
      expect(screen.queryByRole('menuitem', { name: 'Delete account' }) !== null).toBe(offered)
      if (name === 'dan') expect(screen.queryByRole('menuitem', { name: 'Make administrator' })).toBeNull()
      await userEvent.keyboard('{Escape}')
      await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
    }
  })

  it('needs the username and the own password, and shows what is lost', async () => {
    open('users')
    await chooseUserAction('bob', 'Delete account')
    const dialog = await screen.findByRole('dialog', { name: 'Delete the account of bob?' })
    expect(await within(dialog).findByText('This will destroy 1 KB. Files: 12. Folders: 3. Vaults: 1.')).toBeVisible()
    const submit = within(dialog).getByRole('button', { name: 'Schedule deletion' })
    const password = () => within(dialog).getByLabelText(/^Current password/, { selector: 'input' })
    await userEvent.type(password(), 'wrong password')
    expect(submit).toBeDisabled()
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Username' }), 'bob')
    await userEvent.click(submit)
    expect(await within(dialog).findByText('The password is not correct.')).toBeVisible()
    expect(server.sent('POST', /deletion/)).toHaveLength(0)
    await userEvent.clear(password())
    await userEvent.type(password(), 'right password{Enter}')
    expect(await screen.findByRole('region', { name: 'Scheduled deletions' })).toHaveTextContent('Scheduled by ada.')
    expect(server.sent('POST', `/admin/users/${bob}/deletion`)[0]?.body).toEqual({ current_auth_key: 'auth-key', username: 'bob' })
  })

  it('shows every administrator what is planned and lets them cancel it', async () => {
    server.users = server.users.map((entry) => (entry.id === bob ? { ...entry, deletion: planned() } : entry))
    const { router } = open('status')
    await userEvent.click(await screen.findByRole('link', { name: 'Show users' }, find))
    expect(router.state.location.pathname).toBe('/admin/users')
    expect(await screen.findByRole('region', { name: 'Scheduled deletions' }, find)).toHaveTextContent(/Jan 15, 2030.*Scheduled by cleo\./)
    await userEvent.click(screen.getByRole('button', { name: 'Cancel deletion of bob' }))
    await confirm('Cancel deletion')
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Scheduled deletions' })).toBeNull())
    expect(server.sent('DELETE', `/admin/users/${bob}/deletion`)).toHaveLength(1)
  })
})

describe('settings', () => {
  it('confirms and sends a single switch', async () => {
    open('settings')
    await userEvent.click(await screen.findByRole('switch', { name: 'Public links' }, find))
    expect(server.settings.public_links_enabled).toBe(true)
    const dialog = await confirm('Switch off')
    expect(dialog).toHaveTextContent('All existing links stop working at once')
    await waitFor(() => expect(screen.getByRole('switch', { name: 'Public links', hidden: true })).not.toBeChecked())
    expect(server.sent('PATCH', '/admin/settings')[0]?.body).toEqual({ public_links_enabled: false })
  })

  it('sends only the limits that were changed', async () => {
    open('settings')
    const field = await screen.findByRole('textbox', { name: 'Longest life of public links, in days' }, find)
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    await userEvent.type(field, '4000')
    expect(field).toBeInvalid()
    await userEvent.clear(field)
    await userEvent.type(field, '30')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(server.sent('PATCH', '/admin/settings')[0]?.body).toEqual({ max_link_ttl_days: 30 }))
  })

  it('sends the trash share as a percentage', async () => {
    open('settings')
    const field = await screen.findByRole('textbox', { name: 'Share of trash that counts towards storage' }, find)
    await userEvent.clear(field)
    await userEvent.type(field, '1.5')
    expect(field).toBeInvalid()
    await userEvent.clear(field)
    await userEvent.type(field, '0.85')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(server.sent('PATCH', '/admin/settings')[0]?.body).toEqual({ trash_quota_percent: 85 }))
  })

  it('enables the external API and shows its usage', async () => {
    open('api')
    await userEvent.click(await screen.findByRole('switch', { name: 'External API' }, find))
    await confirm('Enable')
    await waitFor(() => expect(server.settings.external_api_enabled).toBe(true))
    expect(await screen.findByRole('table', { name: 'Requests per day' })).toHaveTextContent('2026-12-27')
    expect(screen.getByText('GET /me')).toBeVisible()
  })

  it('converts sizes without turning small limits into unlimited', () => {
    expect(parseGigabytes('')).toBe(0)
    expect(parseGigabytes('2,5')).toBe(2.5 * 1024 ** 3)
    expect(parseGigabytes('0,125')).toBe(0.125 * 1024 ** 3)
    expect(parseGigabytes('1,000')).toBeNull()
    expect(parseGigabytes('0.0000000001')).toBeNull()
    expect(parseGigabytes('-1')).toBeNull()
    expect(toGigabytes(2.5 * 1024 ** 3)).toBe('2.5')
    expect(parseWhole('8761', 8760)).toBeNull()
  })
})

describe('other sections', () => {
  it('shows the code of a new invite once', async () => {
    open('invites')
    await userEvent.click(await screen.findByRole('button', { name: 'Create invite' }, find))
    await userEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Create invite' }))
    expect(await screen.findByText(`${window.location.origin}/register#INVITECODE`)).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(await screen.findByText('Unused invite')).toBeVisible()
    await waitFor(() => expect(document.body).not.toHaveTextContent('INVITECODE'))
  })

  it('cleans the names in invites and backups', async () => {
    const hostile = 'ada\u202E\n x'
    server.invites = [{ id: 'd'.repeat(32), created_by: hostile, created_at: 0, expires_at: null, used_by: hostile }]
    server.backups = [{ name: hostile, size: 1, created_at: 0 }]
    const { unmount } = open('invites')
    expect(await screen.findByText('Used by ada x', undefined, find)).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: /^Delete: Used by ada x, Created .* by ada x\.$/ }))
    expect(await screen.findByText('The account of ada x is not affected.')).toBeVisible()
    unmount()
    open('backups')
    expect((await screen.findByText('ada x', undefined, find)).tagName).toBe('BDI')
  })

  it('loads older events until there are no more', async () => {
    for (let id = 3; id >= 1; id--) {
      server.events.push({ id, at: id, user_id: null, username: null, type: 'login_failed', ip: `192.0.2.${id}`, detail: '' })
    }
    open('events')
    const more = await screen.findByRole('button', { name: 'Load older events' }, find)
    expect(screen.queryByText(/192\.0\.2\.1/)).not.toBeInTheDocument()
    await userEvent.click(more)
    expect(await screen.findByText(/192\.0\.2\.1/)).toBeVisible()
    await userEvent.click(more)
    await waitFor(() => expect(more).not.toBeInTheDocument())
    expect(server.sent('GET', /events/).map(({ url }) => url)).toEqual([
      '/api/v1/admin/events',
      '/api/v1/admin/events?before=2',
      '/api/v1/admin/events?before=1',
    ])
  })

  it('says that database backups lack the files', async () => {
    open('backups')
    expect(await screen.findByText(/do not include the files/, undefined, find)).toBeVisible()
    expect(screen.getByText(/keep backups private/)).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Back up now' }))
    expect(await screen.findByText('pavilion-manual.db')).toBeVisible()
  })

  it('shows the status', async () => {
    open('status')
    expect(await screen.findByText('1.2.3', undefined, find)).toBeVisible()
    expect(screen.getByText('1 d 1 h')).toBeVisible()
  })
})
