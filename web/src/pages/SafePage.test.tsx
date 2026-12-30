import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import { createFolder } from '@/features/safes/safeIndex'
import { safeSessions } from '@/features/safes/safeSession'
import { safeUploads } from '@/features/safes/safeUploads'
import { ACCOUNT_PASSWORD, SAFE_PASSWORD } from '@/features/safes/testing/openSafe'
import { newId } from '@/services/crypto'
import { openTestVault, renderApp, setViewport } from '@/test/utils'
import { retryDefaults } from '@/utils/retry'

vi.mock('@/services/auth/credentials', async (load) => (await import('@/features/safes/testing/openSafe')).mockCredentials(load))

let server: FakeFileServer

beforeEach(() => {
  retryDefaults.baseDelay = 1
  openTestVault()
  server = new FakeFileServer().install()
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:test')
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined)
})

/** The label of a required field ends with an asterisk. */
const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(new RegExp(`^${label}`)), { target: { value } })
const click = async (role: string, name: string | RegExp) => userEvent.click(await screen.findByRole(role, { name }))
const itemNamed = async (name: string) => (await screen.findByText(name, { selector: '[role=grid] [title]' })).closest('[data-id]') as HTMLElement

async function openVault() {
  const id = await safeSessions.create('Private', SAFE_PASSWORD)
  const folderId = newId()
  await safeSessions.change(id, createFolder(folderId, null, 'Letters'))
  await safeUploads.addLocal(id, { files: [{ file: new File(['secret text'], 'note.txt'), path: [] }], folders: [], unreadable: 0 }, folderId)
  await expect.poll(() => safeSessions.get(id)?.tree.size).toBe(2)
  return id
}

it('creates a vault from My Files after a warning', async () => {
  const { router } = renderApp('/files')
  await click('button', 'New')
  await click('menuitem', 'New vault')
  const dialog = await screen.findByRole('dialog', { name: 'New vault' })
  expect(dialog).toHaveTextContent('everything in the vault is lost')
  type('Vault password', SAFE_PASSWORD)
  type('Repeat password', SAFE_PASSWORD)
  const create = within(dialog).getByRole('button', { name: 'Create' })
  expect(create).toBeDisabled()
  await click('checkbox', /nobody can reset/)
  expect(create).toBeEnabled()
  await userEvent.click(create)
  expect(await screen.findByText('This vault is empty')).toBeVisible()
  expect(router.state.location.pathname).toMatch(/^\/vault\/[0-9a-f]{32}$/)
})

it('is listed between the folders of My Files and opens with a password dialog', async () => {
  const id = await openVault()
  safeSessions.lock(id)
  await server.addFolder('Alpha')
  await server.addFolder('Zeta')
  await server.addFile('file.txt', 'x')
  const { router } = renderApp('/files')
  await userEvent.click(await itemNamed('Private'))
  const names = Array.from(document.querySelectorAll('[role=grid] [data-id] [title]'), (element) => element.textContent)
  expect(names).toEqual(['Alpha', 'Private', 'Zeta', 'file.txt'])
  expect(await screen.findByRole('dialog', { name: 'Unlock Private' })).toBeVisible()
  expect(router.state.location.pathname).toBe('/files')
  type('Vault password', 'not the password')
  await click('button', 'Unlock')
  expect(await screen.findByRole('alert')).toBeVisible()
  expect(router.state.location.pathname).toBe('/files')
  type('Vault password', SAFE_PASSWORD)
  await click('button', 'Unlock')

  await userEvent.click(await itemNamed('Letters'))
  await userEvent.click(await itemNamed('note.txt'))
  const viewer = await screen.findByRole('dialog', { name: 'note.txt' })
  expect(await within(viewer).findByText('secret text')).toBeVisible()
  // Neither the address nor the title may give anything away.
  expect(router.state.location.pathname).toBe(`/vault/${id}`)
  expect(router.state.location.search).toBe('')
  expect(document.title).toBe('Vault - Pavilion')

  act(() => safeSessions.lockAll())
  await waitFor(() => expect(router.state.location.pathname).toBe('/files'))
  expect(screen.queryByText('secret text')).toBeNull()
  expect(screen.queryByText('note.txt')).toBeNull()
})

it('asks on its own page when the link is opened directly', async () => {
  const id = await openVault()
  safeSessions.lock(id)
  const { router } = renderApp(`/vault/${id}`)
  expect(await screen.findByRole('heading', { name: 'Private' })).toBeVisible()
  expect(screen.queryByRole('dialog')).toBeNull()
  type('Vault password', SAFE_PASSWORD)
  await click('button', 'Unlock')
  await itemNamed('Letters')
  await click('button', 'My Files')
  expect(router.state.location.pathname).toBe('/files')
})

it('has a menu of its own in My Files and stays out of selections', async () => {
  const id = await openVault()
  await server.addFile('file.txt', 'x')
  renderApp('/files')
  const vault = await itemNamed('Private')
  expect(within(vault).queryByRole('checkbox')).toBeNull()
  await click('checkbox', 'Select all')
  expect(screen.getByRole('toolbar', { name: 'Selection' })).toHaveTextContent('1 selected')
  expect(screen.getByRole('checkbox', { name: 'Select all' })).toBeChecked()
  fireEvent.contextMenu(vault)
  const menu = await screen.findByRole('menu')
  const names = within(menu).getAllByRole('menuitem').map(({ textContent }) => textContent)
  expect(names).toEqual(['Open', 'Lock now', 'Rename vault', 'Change vault password', 'Delete vault'])
  await click('menuitem', 'Lock now')
  expect(safeSessions.get(id)).toBeNull()
  expect(await within(await itemNamed('Private')).findAllByText('Vault, locked')).not.toHaveLength(0)
})

it('offers neither sharing nor stars', async () => {
  const id = await openVault()
  renderApp(`/vault/${id}`)
  fireEvent.contextMenu(await itemNamed('Letters'))
  const menu = await screen.findByRole('menu')
  const names = within(menu).getAllByRole('menuitem').map(({ textContent }) => textContent)
  expect(names).toEqual(['Open', 'Download as ZIP', 'Rename', 'Move', 'Details', 'Delete permanently'])
})

it('refuses files that are dropped on a locked vault', async () => {
  const id = await openVault()
  safeSessions.lock(id)
  renderApp(`/vault/${id}`)
  await screen.findByRole('button', { name: 'Unlock' })
  const file = new File(['x'], 'x.txt')
  fireEvent.drop(window, { dataTransfer: { types: ['Files'], files: [file], items: [{ kind: 'file', getAsFile: () => file, webkitGetAsEntry: () => null }] } })
  expect(await screen.findByText('Unlock the vault before you add files.')).toBeVisible()
  expect(server.uploads.size).toBe(0)
})

it('deletes a vault with the password of the account', async () => {
  const id = await openVault()
  const { router } = renderApp(`/vault/${id}`)
  await click('button', 'Vault options')
  await click('menuitem', 'Delete vault')
  await screen.findByRole('dialog', { name: 'Delete vault' })
  type('Password of your account', ACCOUNT_PASSWORD)
  await click('button', 'Delete vault')
  await waitFor(() => expect(router.state.location.pathname).toBe('/files'))
  expect(server.safes.size).toBe(0)
})

it('deletes a locked vault only after its name was typed', async () => {
  const id = await openVault()
  safeSessions.lock(id)
  renderApp('/files')
  fireEvent.contextMenu(await itemNamed('Private'))
  await click('menuitem', 'Delete vault')
  const dialog = await screen.findByRole('dialog', { name: 'Delete vault' })
  const submit = within(dialog).getByRole('button', { name: 'Delete vault' })
  type('Password of your account', ACCOUNT_PASSWORD)
  type('Vault name', 'private')
  expect(submit).toBeDisabled()
  type('Vault name', 'Private')
  await userEvent.click(submit)
  await waitFor(() => expect(server.safes.size).toBe(0))
})

it('asks for the name as soon as the vault is locked behind the delete dialog', async () => {
  await openVault()
  renderApp('/files')
  fireEvent.contextMenu(await itemNamed('Private'))
  await click('menuitem', 'Delete vault')
  const dialog = await screen.findByRole('dialog', { name: 'Delete vault' })
  type('Password of your account', ACCOUNT_PASSWORD)
  const submit = within(dialog).getByRole('button', { name: 'Delete vault' })
  expect(submit).toBeEnabled()
  expect(within(dialog).queryByLabelText(/^Vault name/)).toBeNull()
  act(() => safeSessions.lockAll())
  expect(submit).toBeDisabled()
  type('Vault name', 'Private')
  expect(submit).toBeEnabled()
})

it('tells the user which number of files was lost, without their names', async () => {
  const id = await openVault()
  renderApp(`/vault/${id}`)
  await itemNamed('Letters')
  server.fail('PUT', /\/index$/, { status: 413, code: 'quota_exceeded' })
  await safeUploads.addLocal(id, { files: [{ file: new File(['x'], 'lost.txt'), path: [] }], folders: [], unreadable: 0 }, null)
  await expect.poll(() => safeUploads.getSnapshot().some(({ status }) => status === 'failed')).toBe(true)
  act(() => safeSessions.lockAll())
  expect(await screen.findByText(/1 file could not be saved to your vault/)).toBeVisible()
  await waitFor(() => expect(screen.queryByText('lost.txt')).toBeNull())
})

it('keeps the header short on mobile, with locking in the menu', async () => {
  setViewport('mobile')
  const id = await openVault()
  const { router } = renderApp(`/vault/${id}`)
  await itemNamed('Letters')
  expect(screen.queryByRole('button', { name: 'Lock now' })).toBeNull()
  await click('button', 'Vault options')
  await click('menuitem', 'Lock now')
  await waitFor(() => expect(router.state.location.pathname).toBe('/files'))
  expect(safeSessions.get(id)).toBeNull()
})

describe('Move', () => {
  it('asks for the password again when the vault is locked meanwhile, instead of moving elsewhere', async () => {
    await openVault()
    const folder = await server.addFolder('Work')
    const file = await server.addFile('plan.txt', 'the plan', folder.id)
    renderApp(`/files/${folder.id}`)
    fireEvent.contextMenu(await itemNamed('plan.txt'))
    await click('menuitem', 'Move')
    const dialog = await screen.findByRole('dialog', { name: /^Move/ })
    await userEvent.click(await within(dialog).findByRole('button', { name: /Private/ }))
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Letters' }))
    const submit = within(dialog).getByRole('button', { name: 'Move here' })
    act(() => safeSessions.lockAll())
    expect(submit).toBeDisabled()
    fireEvent.click(submit)
    await screen.findByRole('dialog', { name: 'Unlock Private' })
    expect(server.nodes.get(file.id)?.parent_id).toBe(folder.id)

    type('Vault password', SAFE_PASSWORD)
    await click('button', 'Unlock')
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Unlock Private' })).toBeNull())
    // The folder that was open before is open again.
    expect(within(dialog).getByText('Letters').closest('[aria-current=page]')).not.toBeNull()
    expect(submit).toBeEnabled()

    act(() => safeSessions.lockAll())
    const unlock = await screen.findByRole('dialog', { name: 'Unlock Private' })
    await userEvent.click(within(unlock).getByRole('button', { name: 'Cancel' }))
    expect(await within(dialog).findByRole('button', { name: 'Work' })).toBeVisible()
  })

  it('lists vaults next to folders and asks for the password', async () => {
    const id = await openVault()
    safeSessions.lock(id)
    const file = await server.addFile('plan.txt', 'the plan')
    renderApp('/files')
    fireEvent.contextMenu(await itemNamed('plan.txt'))
    expect(screen.queryByRole('menuitem', { name: /vault/ })).toBeNull()
    await click('menuitem', 'Move')
    const dialog = await screen.findByRole('dialog', { name: /^Move/ })
    await userEvent.click(await within(dialog).findByRole('button', { name: /Private/ }))
    await screen.findByRole('dialog', { name: 'Unlock Private' })
    type('Vault password', SAFE_PASSWORD)
    await click('button', 'Unlock')
    expect(await within(dialog).findByText(/shares of these items end/)).toBeVisible()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Letters' }))
    await click('button', 'Move here')
    expect(await screen.findByText('Moved to the vault')).toBeVisible()
    expect(server.nodes.has(file.id)).toBe(false)
    const entries = Array.from(safeSessions.get(id)?.tree.values() ?? [])
    const moved = entries.find(({ name }) => name === 'plan.txt')
    expect(entries.find((entry) => entry.id === moved?.parentId)?.name).toBe('Letters')
  })
})
