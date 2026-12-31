import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nodeStore } from '@/features/files/nodeStore'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import { sealMetadata, toBase64Url } from '@/services/crypto'
import { openTestVault, renderApp, setViewport } from '@/test/utils'
import { retryDefaults } from '@/utils/retry'

let server: FakeFileServer

beforeEach(async () => {
  retryDefaults.baseDelay = 1
  openTestVault()
  server = new FakeFileServer().install()
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:test')
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined)
  await server.addFile('beta.txt', 'beta text')
  await server.addFile('alpha.txt', 'alpha text')
  const folder = await server.addFolder('Folder')
  await server.addFile('inner.txt', 'inner text', folder.id)
})

async function openGrid(path = '/files', name = 'My Files') {
  const app = renderApp(path)
  const grid = await screen.findByRole('grid', { name }, { timeout: 10_000 })
  return { ...app, grid }
}

const itemNamed = (name: string) => screen.getByText(name, { selector: '[role=grid] [title]' }).closest('[data-id]') as HTMLElement
const labels = (grid: HTMLElement) =>
  Array.from(grid.querySelectorAll('[data-id]'), (element) => element.querySelector('[title]')?.textContent)
const selectedNames = (grid: HTMLElement) =>
  Array.from(grid.querySelectorAll('[data-id][aria-selected=true]'), (element) => element.querySelector('[title]')?.textContent)
const chooseItem = async (name: string) => userEvent.click(await screen.findByRole('menuitem', { name }))

describe.each(['list', 'grid'])('%s view', (view) => {
  beforeEach(() => localStorage.setItem('pavilion-files-grid', String(view === 'grid')))

  it('opens a file with a click and without selecting it', async () => {
    const { grid } = await openGrid()
    await userEvent.click(itemNamed('alpha.txt'))
    expect(await within(await screen.findByRole('dialog', { name: 'alpha.txt' })).findByText('alpha text')).toBeVisible()
    expect(selectedNames(grid)).toEqual([])
  })

  it('previews with the keyboard, selects with Ctrl and opens a folder with a click', async () => {
    const { grid, router } = await openGrid()
    expect(labels(grid)).toEqual(['Folder', 'alpha.txt', 'beta.txt'])
    grid.focus()
    await userEvent.keyboard(view === 'grid' ? '{ArrowDown}{ArrowRight}' : '{ArrowDown}{ArrowDown}')
    expect(selectedNames(grid)).toEqual(['alpha.txt'])
    const panel = await screen.findByRole('complementary', { name: 'alpha.txt' })
    expect(await within(panel).findByText('alpha text')).toBeVisible()

    const user = userEvent.setup()
    await user.keyboard('{Control>}')
    await user.click(itemNamed('Folder'))
    await user.keyboard('{/Control}')
    expect(selectedNames(grid)).toEqual(['Folder', 'alpha.txt'])
    expect(screen.getByRole('toolbar', { name: 'Selection' })).toHaveTextContent('2 selected')

    await userEvent.click(itemNamed('Folder'))
    expect(await screen.findByText('inner.txt')).toBeVisible()
    expect(router.state.location.pathname).toMatch(/^\/files\/[0-9a-f]{32}$/)
    expect(screen.getByRole('navigation', { name: 'Folder path' })).toHaveTextContent('My Files')
    expect(document.title).toBe('My Files - Pavilion')
  })

  it('works with the keyboard', async () => {
    const { grid } = await openGrid()
    grid.focus()
    await userEvent.keyboard(view === 'grid' ? '{ArrowDown}{ArrowRight}' : '{ArrowDown}{ArrowDown}')
    expect(selectedNames(grid)).toEqual(['alpha.txt'])
    expect(grid.getAttribute('aria-activedescendant')).toBe(itemNamed('alpha.txt').id)
    await userEvent.keyboard('{Shift>}{End}{/Shift}')
    expect(selectedNames(grid)).toEqual(['alpha.txt', 'beta.txt'])
    await userEvent.keyboard('{Control>}a{/Control}')
    expect(selectedNames(grid)).toHaveLength(3)
    await userEvent.keyboard('{Escape}')
    expect(selectedNames(grid)).toEqual([])
    await userEvent.keyboard('{End}{F2}')
    const input = await screen.findByRole('textbox', { name: 'Name' })
    await userEvent.clear(input)
    await userEvent.type(input, 'gamma.txt{Enter}')
    await waitFor(() => expect(labels(grid)).toEqual(['Folder', 'alpha.txt', 'gamma.txt']))
  })

  it('offers a ZIP file for folders and several items, but not for one file', async () => {
    const { grid } = await openGrid()
    const labelsFor = async (name: string) => {
      fireEvent.contextMenu(itemNamed(name), { clientX: 10, clientY: 10 })
      const entries = within(await screen.findByRole('menu')).getAllByRole('menuitem').map((entry) => entry.textContent)
      await userEvent.keyboard('{Escape}')
      await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
      return entries
    }
    expect(await labelsFor('beta.txt')).not.toContain('Download as ZIP')
    expect(await labelsFor('Folder')).toContain('Download as ZIP')
    grid.focus()
    await userEvent.keyboard('{Control>}a{/Control}')
    expect(await labelsFor('beta.txt')).toContain('Download as ZIP')
  })

  it('offers the same actions in the context menu', async () => {
    const { grid } = await openGrid()
    fireEvent.contextMenu(itemNamed('beta.txt'), { clientX: 10, clientY: 10 })
    expect(selectedNames(grid)).toEqual(['beta.txt'])
    const menu = await screen.findByRole('menu', { name: 'beta.txt' })
    const actions = within(menu).getAllByRole('menuitem').map((entry) => entry.textContent)
    expect(actions).toEqual(expect.arrayContaining(['Open', 'Download', 'Add star', 'Rename', 'Move', 'Copy', 'Details', 'Move to trash']))
    await chooseItem('Move to trash')
    await waitFor(() => expect(labels(grid)).toEqual(['Folder', 'alpha.txt']))
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    await waitFor(() => expect(labels(grid)).toEqual(['Folder', 'alpha.txt', 'beta.txt']))
  })
})

describe('mobile', () => {
  beforeEach(() => setViewport('mobile'))

  it('opens with a tap and shows the actions in a sheet', async () => {
    await openGrid()
    await userEvent.click(screen.getByRole('button', { name: 'Actions for beta.txt' }))
    const sheet = await screen.findByRole('dialog', { name: 'beta.txt' })
    expect(within(sheet).getByRole('menuitem', { name: 'Rename' })).toBeVisible()
    await userEvent.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    await userEvent.click(itemNamed('beta.txt'))
    expect(await within(await screen.findByRole('dialog', { name: 'beta.txt' })).findByText('beta text')).toBeVisible()
  })

  it('selects with a long press and then with taps', async () => {
    const { grid } = await openGrid()
    fireEvent.pointerDown(itemNamed('beta.txt'), { pointerType: 'touch' })
    await waitFor(() => expect(selectedNames(grid)).toEqual(['beta.txt']))
    fireEvent.pointerUp(itemNamed('beta.txt'), { pointerType: 'touch' })
    fireEvent.click(itemNamed('beta.txt'))
    expect(selectedNames(grid)).toEqual(['beta.txt'])
    fireEvent.pointerDown(itemNamed('alpha.txt'), { pointerType: 'touch' })
    fireEvent.pointerUp(itemNamed('alpha.txt'), { pointerType: 'touch' })
    fireEvent.click(itemNamed('alpha.txt'))
    expect(selectedNames(grid)).toEqual(['alpha.txt', 'beta.txt'])
  })
})

describe('pages', () => {
  it('moves items with the folder picker, which cannot enter the moved folder', async () => {
    const { grid } = await openGrid()
    await userEvent.click(within(grid).getByRole('checkbox', { name: 'Select all' }))
    await userEvent.click(within(grid).getByRole('checkbox', { name: 'Select beta.txt' }))
    const toolbar = within(screen.getByRole('toolbar'))
    for (const name of ['Move', 'Copy', 'Move to trash']) expect(toolbar.queryByRole('button', { name })).toBeNull()
    await userEvent.click(toolbar.getByRole('button', { name: 'More actions' }))
    await chooseItem('Move')
    const dialog = await screen.findByRole('dialog', { name: 'Move 2 items' })
    expect(await within(dialog).findByRole('button', { name: 'Folder' })).toHaveAttribute('aria-disabled', 'true')
    expect(within(dialog).getByRole('button', { name: 'Move here' })).toBeDisabled()
  })

  it('searches names in all folders and keeps an unreadable item manageable', async () => {
    const broken = await server.addFile('broken.txt', 'x')
    server.update(broken.id, { meta_envelope: broken.meta_envelope.replace(/.{8}$/, 'AAAAAAAA') })
    const { grid, router } = await openGrid()
    expect(labels(grid)).toEqual(['Folder', 'alpha.txt', 'beta.txt', 'Unreadable file'])
    await userEvent.click(itemNamed('Unreadable file'))
    expect(await screen.findByText(/could not be decrypted/)).toBeVisible()
    await userEvent.type(screen.getByRole('textbox', { name: 'Search files' }), 'INNER')
    const results = await screen.findByRole('grid', { name: 'Search results' })
    expect(labels(results)).toEqual(['inner.txt'])
    expect(results).toHaveTextContent('My Files / Folder')
    expect(router.state.location.search).toBe('')
  })

  it('restores, deletes and empties the trash', async () => {
    for (const node of server.children(null)) server.update(node.id, { trashed_at: 1 })
    const { grid } = await openGrid('/trash', 'Trash')
    await userEvent.click(screen.getByRole('button', { name: 'Actions for alpha.txt' }))
    await chooseItem('Restore')
    await waitFor(() => expect(labels(grid)).not.toContain('alpha.txt'))
    await userEvent.click(within(grid).getByRole('checkbox', { name: 'Select beta.txt' }))
    grid.focus()
    await userEvent.keyboard('{Delete}')
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(labels(grid)).toEqual(['Folder']))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    await userEvent.click(screen.getByRole('button', { name: 'Empty trash' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Empty trash' }))
    expect(await screen.findByText('The trash is empty')).toBeVisible()
    expect(server.nodes.size).toBe(1)
  })

  it('says when items in the trash are deleted', async () => {
    const [folder, file] = server.children(null)
    if (!folder || !file) throw new Error('No items')
    server.update(folder.id, { trashed_at: Date.now() - 1000 })
    server.update(file.id, { trashed_at: Date.now() - 29.5 * 86_400_000 })
    const { grid } = await openGrid('/trash', 'Trash')
    expect(screen.getByText(/deleted permanently 30 days after you move them here/)).toBeVisible()
    expect(within(grid).getByText('30 days left')).toBeVisible()
    expect(within(grid).getByText('1 day left')).toBeVisible()
  })

  it('renders only the visible part of a large folder', async () => {
    const [template] = server.children(null)
    if (!template) throw new Error('No template')
    for (let index = 0; index < 3000; index++) {
      const id = index.toString(16).padStart(32, '0')
      server.nodes.set(id, { ...template, id })
    }
    const { grid } = await openGrid()
    expect(Number(grid.getAttribute('aria-rowcount'))).toBeGreaterThan(3000)
    expect(grid.querySelectorAll('[data-id]').length).toBeLessThan(80)
  })

  it('explains a missing folder and a failed request', async () => {
    renderApp(`/files/${'f'.repeat(32)}`)
    expect(await screen.findByText('Folder not found')).toBeVisible()
  })

  it('recovers from a failed request', async () => {
    server.fail('GET', /parent=root/, 'network')
    renderApp('/files')
    await userEvent.click(await screen.findByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('grid')).toBeVisible()
  })
})

describe('folder size', () => {
  const showsSize = (name: string, size: string) => waitFor(() => expect(itemNamed(name)).toHaveTextContent(size))

  beforeEach(async () => {
    const [folder] = server.children(null).filter((node) => node.kind === 'folder')
    const nested = await server.addFolder('Nested', folder?.id)
    await server.addFile('deep.txt', 'x'.repeat(90), nested.id)
  })

  it.each(['list', 'grid'])('shows in the %s and in the details, and follows changes', async (view) => {
    localStorage.setItem('pavilion-files-grid', String(view === 'grid'))
    await openGrid()
    await showsSize('Folder', '100 B')
    fireEvent.contextMenu(itemNamed('Folder'), { clientX: 10, clientY: 10 })
    await chooseItem('Details')
    const panel = await screen.findByRole('complementary', { name: 'Folder' })
    expect(within(panel).getByText('100 B')).toBeVisible()

    const added = await server.addFile('more.txt', 'x'.repeat(100), itemNamed('Folder').dataset.id)
    await act(() => nodeStore.apply([added]))
    await showsSize('Folder', '200 B')
    expect(within(panel).getByText('200 B')).toBeVisible()
  })

  it('shows for nested folders in search results without asking the server', async () => {
    await openGrid()
    await showsSize('Folder', '100 B')
    const asked = server.count('GET', /^\/nodes\/sizes/)
    await userEvent.type(screen.getByRole('textbox', { name: 'Search files' }), 'nested')
    await screen.findByRole('grid', { name: 'Search results' })
    await showsSize('Nested', '90 B')
    expect(server.count('GET', /^\/nodes\/sizes/)).toBe(asked)
  })

  it('orders folders by size', async () => {
    await server.addFile('big.txt', 'x'.repeat(500), (await server.addFolder('Zoo')).id)
    const { grid } = await openGrid()
    await showsSize('Zoo', '500 B')
    // The narrow layout of the test hides the header.
    const header = within(grid).getByRole('button', { name: 'Size', hidden: true })
    fireEvent.click(header)
    fireEvent.click(header)
    expect(labels(grid).slice(0, 2)).toEqual(['Zoo', 'Folder'])
  })

  it('stays when the user comes back, even if sizes cannot be loaded again', async () => {
    const { router } = await openGrid()
    await showsSize('Folder', '100 B')
    await userEvent.click(itemNamed('Folder'))
    await showsSize('Nested', '90 B')
    server.fail('GET', /^\/nodes\/sizes/, { status: 500, code: 'internal' })
    const asked = server.count('GET', /^\/nodes\/sizes/)
    await act(() => router.navigate(-1))
    await screen.findByRole('grid', { name: 'My Files' })
    expect(itemNamed('Folder')).toHaveTextContent('100 B')
    await waitFor(() => expect(server.count('GET', /^\/nodes\/sizes/)).toBe(asked + 1))
    expect(itemNamed('Folder')).toHaveTextContent('100 B')
  })

  it('keeps the list usable when sizes cannot be loaded', async () => {
    server.fail('GET', /^\/nodes\/sizes/, { status: 500, code: 'internal' })
    const { grid } = await openGrid()
    await waitFor(() => expect(server.count('GET', /^\/nodes\/sizes/)).toBe(1))
    expect(labels(grid)).toEqual(['Folder', 'alpha.txt', 'beta.txt'])
  })
})

describe('changes from elsewhere', () => {
  it('does not overwrite a description that another device saved while typing', async () => {
    const { grid } = await openGrid()
    grid.focus()
    await userEvent.keyboard('{ArrowDown}{ArrowDown}')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Description' }), 'mine')

    const id = itemNamed('alpha.txt').dataset.id ?? ''
    const read = async () => {
      const node = server.nodes.get(id)
      const [item] = node ? await nodeStore.decrypt([node]) : []
      if (!item?.readable) throw new Error('The test file is not readable')
      return item
    }
    const item = await read()
    const changed = toBase64Url(await sealMetadata(item.key, { ...item.meta, description: 'theirs' }, id))
    server.nodes.set(id, { ...item.node, meta_envelope: changed, revision: item.node.revision + 1 })
    const listed = server.count('GET', /^\/nodes\?/)
    act(() => void window.dispatchEvent(new Event('online')))
    await expect.poll(() => server.count('GET', /^\/nodes\?/)).toBeGreaterThan(listed)
    await new Promise((resolve) => setTimeout(resolve, 100))

    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(/changed somewhere else/)).toBeVisible()
    expect((await read()).meta.description).toBe('theirs')
    // Saving again after the warning is a decision.
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(async () => expect((await read()).meta.description).toBe('mine'))
  })

  it('asks for a name before it creates a folder', async () => {
    await openGrid()
    await userEvent.click(screen.getByRole('button', { name: 'New' }))
    await chooseItem('New folder')
    const dialog = await screen.findByRole('dialog', { name: 'New folder' })
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create' }))
    expect(within(dialog).getByRole('textbox', { name: 'Name' })).toBeInvalid()
  })
})
