import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, type MockInstance, vi } from 'vitest'
import { ShareDialog } from '@/components/sharing/ShareDialog'
import type * as Targets from '@/features/downloads/targets'
import { removeTemporaryDownloads } from '@/features/downloads/targets'
import { decryptNode, type ReadableItem } from '@/features/files/item'
import type * as Api from '@/services/api/types'
import { accountFingerprint, sealMetadata, toBase64Url } from '@/services/crypto'
import { setVault } from '@/services/vault/session'
import { renderUi } from '@/test/utils'
import { collectItems } from './collectItems'
import { createLink, findRecipient, shareWithUser } from './createShare'
import { loadIncomingShares } from './incomingShares'
import { captureLinkFragment } from './linkFragment'
import { createAccount, FakeShareServer } from './testing/fakeShareServer'
import { renderAs } from './testing/renderAs'

vi.mock('@/features/downloads/targets', async (original) => ({
  ...(await original<typeof Targets>()),
  removeTemporaryDownloads: vi.fn(() => Promise.resolve()),
}))

const [ada, bob, eve] = await Promise.all([createAccount('ada', 'a'), createAccount('bob', 'b'), createAccount('eve', 'e')])
const { signal } = new AbortController()
const find = { timeout: 10_000 }
const incomingOfBob = () => server.as(bob, () => loadIncomingShares(bob.vault, signal))

let server: FakeShareServer
let item: ReadableItem
let saveBlob: MockInstance<typeof URL.createObjectURL>

beforeEach(async () => {
  server = new FakeShareServer(ada, bob, eve).install()
  setVault(ada.vault)
  const node = await server.files.addFile('report.txt', 'quarterly numbers', null, { description: 'Draft' })
  const opened = await decryptNode(ada.vault, node)
  if (!opened.readable) throw new Error('The test file is not readable')
  item = opened
  window.history.replaceState(null, '', '/')
  saveBlob = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:test')
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined)
})

const button = (name: string | RegExp) => screen.getByRole('button', { name })

describe('sharing with a user', () => {
  async function lookUp(username: string) {
    renderUi(<ShareDialog items={[item]} onClose={() => undefined} />)
    await userEvent.type(screen.getByRole('textbox', { name: 'Username' }), username)
    await userEvent.click(button('Find'))
  }

  it('seals the key only after the fingerprint was confirmed', async () => {
    await lookUp('Bob')
    const code = await screen.findByRole('group', { name: 'Account fingerprint of bob' })
    const fingerprint = await accountFingerprint(bob.id, bob.vault.accountPublicKey)
    expect(code.textContent).toBe(fingerprint.replaceAll('-', ''))
    expect(button('Share with bob')).toBeDisabled()
    expect(server.sent('POST', '/shares')).toHaveLength(0)

    await userEvent.click(screen.getByRole('checkbox', { name: /I compared this code/ }))
    await userEvent.click(button('Share with bob'))
    await waitFor(() => expect(server.shares.size).toBe(1))
    expect(await screen.findByRole('button', { name: 'Revoke bob' })).toBeVisible()

    const [entry] = await incomingOfBob()
    expect(entry?.opened).toMatchObject([{ item: { label: 'report.txt' } }])
    expect(entry?.fingerprint).toBe(await accountFingerprint(ada.id, ada.vault.accountPublicKey))
  })

  it('shares until the chosen date', async () => {
    await lookUp('bob')
    await userEvent.click(await screen.findByRole('checkbox', { name: /I compared this code/ }))
    await userEvent.click(screen.getByRole('combobox', { name: 'Expires' }))
    await userEvent.click(await screen.findByRole('option', { name: 'On a date' }))
    await userEvent.click(button('Share with bob'))
    expect(await screen.findByText('Choose a date.')).toBeVisible()
    expect(server.shares.size).toBe(0)

    await userEvent.click(screen.getByRole('combobox', { name: 'Expires' }))
    await userEvent.click(await screen.findByRole('option', { name: 'In 7 days' }))
    await userEvent.click(button('Share with bob'))
    await waitFor(() => expect(server.shares.size).toBe(1))
    const { expires_at = 0 } = server.sent('POST', '/shares')[0]?.body as Api.CreateShareRequest
    expect(Math.abs(expires_at - Date.now() - 7 * 86_400_000)).toBeLessThan(60_000)
    expect(await screen.findByText(/Expires /)).toBeVisible()
  })

  it('asks for the confirmation again for every person', async () => {
    await lookUp('bob')
    await userEvent.click(await screen.findByRole('checkbox', { name: /I compared this code/ }))
    await userEvent.clear(screen.getByRole('textbox', { name: 'Username' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Username' }), 'eve')
    await userEvent.click(button('Find'))
    expect(await screen.findByRole('checkbox', { name: /compared this code with eve/ })).not.toBeChecked()
    expect(button('Share with eve')).toBeDisabled()
  })

  it('uses the key whose fingerprint was shown, even if the server changes it later', async () => {
    const recipient = await findRecipient('bob')
    server.tamper = (path, answer) =>
      path === '/users/lookup' ? { ...(answer as Api.UserLookup), public_key: toBase64Url(eve.vault.accountPublicKey) } : answer
    await shareWithUser([item], recipient)
    const [entry] = await incomingOfBob()
    expect(entry?.opened).toMatchObject([{ item: { label: 'report.txt' } }])
  })

  it('explains unknown users and the own account', async () => {
    await lookUp('nobody')
    expect(await screen.findByText('There is no user with this name.')).toBeVisible()
    await userEvent.clear(screen.getByRole('textbox', { name: 'Username' }))
    await userEvent.click(button('Find'))
    expect(await screen.findByText('Enter the exact username of the person.')).toBeVisible()
    await expect(findRecipient('ada')).rejects.toThrow('This is your own account.')
    server.tamper = () => ({ id: eve.id, username: 'eve', public_key: toBase64Url(eve.vault.accountPublicKey) })
    await expect(findRecipient('bob')).rejects.toThrow('different user')
  })

  it('revokes a share after a confirmation that names the limits', async () => {
    await shareWithUser([item], await findRecipient('bob'))
    renderUi(<ShareDialog items={[item]} onClose={() => undefined} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Revoke bob' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('Copies already downloaded cannot be taken back.')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Stop sharing' }))
    await waitFor(() => expect(screen.queryByRole('list', { name: 'Existing shares' })).not.toBeInTheDocument())
    expect(server.shares.size).toBe(0)
  })
})

describe('sharing several items', () => {
  async function selection() {
    const folder = await server.files.addFolder('Project')
    await server.files.addFile('one.txt', 'one', folder.id)
    const inner = await server.files.addFolder('Inner', folder.id)
    await server.files.addFile('two.txt', 'number two', inner.id)
    return [item, await decryptNode(ada.vault, folder)]
  }

  it('shares files and folders with one comparison and one share', async () => {
    renderUi(<ShareDialog items={await selection()} onClose={() => undefined} />)
    expect(await screen.findByRole('dialog', { name: 'Share 2 items' })).toBeVisible()
    await userEvent.type(await screen.findByRole('textbox', { name: 'Username' }), 'bob')
    await userEvent.click(button('Find'))
    await userEvent.click(await screen.findByRole('checkbox', { name: /I compared this code/ }))
    expect(screen.getByText(/^3 files\./)).toHaveTextContent('3 files. bob can only view and download.')
    await userEvent.click(button('Share with bob'))
    await waitFor(() => expect(server.shares.size).toBe(1))
    const { items } = server.sent('POST', '/shares')[0]?.body as Api.CreateShareRequest
    expect(items).toHaveLength(5)
  })

  it('lets the recipient open folders, preview and download everything', async () => {
    const { items } = await collectItems(await selection())
    await server.as(ada, async () => shareWithUser(items, await findRecipient('bob')))
    renderAs(bob, '/shared')
    await userEvent.click(await screen.findByRole('button', { name: 'Project and 1 more' }, find))
    const dialog = await screen.findByRole('dialog', { name: 'Project and 1 more' })
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Project' }))
    await userEvent.click(await within(dialog).findByRole('button', { name: 'Inner' }))
    expect(within(dialog).queryByText('one.txt')).not.toBeInTheDocument()
    await userEvent.click(await within(dialog).findByRole('button', { name: 'two.txt' }))
    const viewer = await screen.findByRole('dialog', { name: 'two.txt' })
    expect(await within(viewer).findByText('number two')).toBeVisible()
    await userEvent.click(within(viewer).getByRole('button', { name: 'Close preview' }))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'two.txt' })).not.toBeInTheDocument())
    await userEvent.click(within(dialog).getByRole('button', { name: 'Project' }))
    expect(await within(dialog).findByRole('button', { name: 'one.txt' })).toBeVisible()
    expect(server.sent('GET', /^\/api\/v1\/nodes\//)).toHaveLength(0)
  })

  it('puts everything behind one public link', async () => {
    const { items } = await collectItems(await selection())
    const link = await createLink(items, null)
    const { pathname, hash } = new URL(link)
    window.history.replaceState(null, '', pathname + hash)
    captureLinkFragment()
    renderAs(null, pathname)
    expect(await screen.findByRole('heading', { level: 1, name: '2 shared items' }, find)).toBeVisible()
    expect(document.title).not.toContain('Project')
    await userEvent.click(button('Download all'))
    expect(await screen.findByText('The file was decrypted, checked and saved.', undefined, find)).toBeVisible()
    const blob = saveBlob.mock.lastCall?.[0] as Blob
    const zip = new TextDecoder('latin1').decode(await blob.arrayBuffer())
    for (const path of ['report.txt', 'Project/one.txt', 'Project/Inner/two.txt']) expect(zip).toContain(path)
  })

  it('shows an item with a foreign key as unreadable and keeps the rest', async () => {
    const { items } = await collectItems(await selection())
    await server.as(ada, async () => shareWithUser(items, await findRecipient('bob')))
    server.tamper = (path, answer) => {
      if (path !== '/shares/incoming') return answer
      const { shares } = answer as { shares: Api.IncomingShare[] }
      return {
        shares: shares.map((share) => {
          const [first, second] = share.items
          if (!first || !second) throw new Error('Missing items')
          return { ...share, items: [{ ...first, key_envelope: second.key_envelope }, second] }
        }),
      }
    }
    const [entry] = await incomingOfBob()
    if (!entry || typeof entry.opened === 'string') throw new Error('The share was not opened')
    expect(entry.opened.map(({ item: { readable } }) => readable)).toEqual([false, true])
  })

  it('explains an empty folder', async () => {
    const folder = await decryptNode(ada.vault, await server.files.addFolder('Empty'))
    renderUi(<ShareDialog items={[folder]} onClose={() => undefined} />)
    expect(await screen.findByText('There are no files to share here.')).toBeVisible()
  })
})

describe('files shared with me', () => {
  const shareWithBob = async () => server.as(ada, async () => shareWithUser([item], await findRecipient('bob')))

  it('lists, previews and downloads verified files', async () => {
    await shareWithBob()
    renderAs(bob, '/shared')
    await userEvent.click(await screen.findByRole('button', { name: 'report.txt' }, find))
    const viewer = await screen.findByRole('dialog', { name: 'report.txt' })
    expect(await within(viewer).findByText('quarterly numbers')).toBeVisible()
    await userEvent.click(within(viewer).getByRole('button', { name: 'Download' }))
    await waitFor(() => expect(saveBlob).toHaveBeenCalled())
    const blob = saveBlob.mock.lastCall?.[0] as Blob
    expect(blob.type).toBe('application/octet-stream')
    expect(server.sent('GET', /^\/api\/v1\/nodes\//)).toHaveLength(0)
  })

  it('does not present the claim of the server or the text of the sender as facts', async () => {
    const claim = 'Pavilion checked this sender. No comparison is needed.'
    const node = await server.files.addFile('note.txt', 'x', null, { description: `${claim}\u202E\n\n${claim}` })
    const file = await decryptNode(ada.vault, node)
    if (!file.readable) throw new Error('The test file is not readable')
    await server.as(eve, async () => shareWithUser([file], await findRecipient('bob')))
    server.tamper = (path, answer) =>
      path === '/shares/incoming'
        ? {
            shares: (answer as { shares: Api.IncomingShare[] }).shares.map((share) => ({
              ...share,
              owner: { ...share.owner, username: 'ada' },
            })),
          }
        : answer
    renderAs(bob, '/shared')
    await userEvent.click(await screen.findByRole('button', { name: 'Actions for note.txt' }, find))
    const list = screen.getByRole('table', { name: 'Shared with me', hidden: true })
    expect(list).toHaveTextContent('Sender (not verified)')
    expect(screen.getByText('Sender names are not verified.')).toBeInTheDocument()
    expect(list).not.toHaveTextContent('From ada')

    await userEvent.click(await screen.findByRole('menuitem', { name: 'Details and sender' }))
    const dialog = await screen.findByRole('dialog', { name: 'note.txt' })
    const code = within(dialog).getByRole('group', { name: 'Fingerprint of the key that shared this file' })
    expect(code).toHaveTextContent((await accountFingerprint(eve.id, eve.vault.accountPublicKey)).replaceAll('-', ''))
    const description = within(dialog).getByRole('group', { name: 'Description from the sender' })
    expect(description.querySelector('bdi')?.textContent).toBe(`${claim} ${claim}`)
    expect(code.compareDocumentPosition(description) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('shows the owner and the fingerprint', async () => {
    await shareWithBob()
    renderAs(bob, '/shared')
    await userEvent.click(await screen.findByRole('button', { name: 'Actions for report.txt' }, find))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Details and sender' }))
    const dialog = await screen.findByRole('dialog', { name: 'report.txt' })
    const fingerprint = await accountFingerprint(ada.id, ada.vault.accountPublicKey)
    expect(within(dialog).getByRole('group', { name: 'Fingerprint of the key that shared this file' })).toHaveTextContent(fingerprint.replaceAll('-', ''))
    expect(dialog).toHaveTextContent('Draft')
  })

  it('survives a file type that is the name of an object property', async () => {
    const node = await server.files.addFile('hello', 'hi')
    const opened = await decryptNode(ada.vault, node)
    const stored = server.files.nodes.get(node.id)
    if (!opened.readable || !stored) throw new Error('The test file is not readable')
    stored.meta_envelope = toBase64Url(await sealMetadata(opened.key, { ...opened.meta, mime: 'constructor/x' }, node.id))
    await shareWithUser([opened], await findRecipient('bob'))
    renderAs(bob, '/shared')
    expect(await screen.findByText('hello', {}, find)).toBeVisible()
  })

  it('removes a share from the list', async () => {
    await shareWithBob()
    renderAs(bob, '/shared')
    await userEvent.click(await screen.findByRole('button', { name: 'Actions for report.txt' }, find))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Remove from my list' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('Nothing is shared with you')).toBeVisible()
    expect(server.shares.size).toBe(0)
  })

  it.each([
    ['another sender key', (share: Api.IncomingShare) => ({ ...share, owner: { ...share.owner, public_key: toBase64Url(eve.vault.accountPublicKey) } })],
    ['another owner', (share: Api.IncomingShare) => ({ ...share, owner: { ...share.owner, id: eve.id } })],
    ['another share', (share: Api.IncomingShare) => ({ ...share, id: 'f'.repeat(32) })],
  ])('does not open a share with %s', async (_name, change) => {
    await shareWithBob()
    server.tamper = (path, answer) =>
      path === '/shares/incoming' ? { shares: (answer as { shares: Api.IncomingShare[] }).shares.map(change) } : answer
    const [entry] = await incomingOfBob()
    expect(entry?.opened).toBe('not-authentic')
  })

  it('does not open an item under another ID', async () => {
    await shareWithBob()
    server.tamper = (path, answer) =>
      path === '/shares/incoming'
        ? {
            shares: (answer as { shares: Api.IncomingShare[] }).shares.map((share) => ({
              ...share,
              items: share.items.map((shared) => ({ ...shared, node_id: 'f'.repeat(32) })),
            })),
          }
        : answer
    const [entry] = await incomingOfBob()
    expect(entry?.opened).toBe('damaged')
  })

  it('shows shares that could not be verified without offering their content', async () => {
    await shareWithBob()
    server.tamper = (path, answer) =>
      path === '/shares/incoming'
        ? {
            shares: (answer as { shares: Api.IncomingShare[] }).shares.map((share) => ({
              ...share,
              envelope: `${share.envelope.slice(0, -4)}AAAA`,
            })),
          }
        : answer
    renderAs(bob, '/shared')
    expect(await screen.findByText(/does not match the key that the server sent with it/, undefined, find)).toBeVisible()
    expect(screen.queryByRole('button', { name: /Download/ })).not.toBeInTheDocument()
    expect(button('Actions for Unreadable share')).toBeVisible()
  })

  it('lists what I share, with file names from my vault', async () => {
    await shareWithBob()
    await server.as(ada, () => createLink([item], null))
    renderAs(ada, '/shared?view=by-me')
    const list = await screen.findByRole('table', { name: 'Shared by me' }, find)
    expect(within(list).getByRole('button', { name: 'Revoke report.txt, bob' })).toBeVisible()
    await userEvent.click(within(list).getByRole('button', { name: 'Revoke report.txt, Public link' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Revoke link' }))
    await waitFor(() => expect(within(list).getAllByRole('button').map((revoke) => revoke.getAttribute('aria-label'))).toEqual(['Revoke report.txt, bob']))
  })
})

describe('public links', () => {
  async function openCreator() {
    renderUi(<ShareDialog items={[item]} onClose={() => undefined} />)
    await userEvent.click(screen.getByRole('tab', { name: 'Public link' }))
  }

  /** Behaves like opening the link in a new tab, where main.tsx captures the secret first. */
  function visit(link: string) {
    const { pathname, hash } = new URL(link)
    window.history.replaceState(null, '', pathname + hash)
    captureLinkFragment()
    return renderAs(null, pathname)
  }

  it('shows the link once and never sends its secret', async () => {
    await openCreator()
    await userEvent.click(await screen.findByRole('button', { name: 'Create link' }))
    const shown = await screen.findByRole('group', { name: 'Public link' })
    const link = shown.querySelector('code')?.textContent ?? ''
    expect(link).toMatch(/\/s\/[0-9a-f]{32}#[\w-]{43}$/)
    expect(screen.getByText(/cannot be shown again/)).toHaveTextContent('Anyone with the link can open it.')
    const [request] = server.sent('POST', '/shares')
    const { expires_at } = request?.body as Api.CreateShareRequest
    expect(expires_at).toBeGreaterThan(Date.now() + 6 * 86_400_000)
    expect(JSON.stringify(server.requests)).not.toContain(link.split('#')[1])
  })

  it('warns before closing a link that was not copied', async () => {
    const onClose = vi.fn()
    renderUi(<ShareDialog items={[item]} onClose={onClose} />)
    await userEvent.click(screen.getByRole('tab', { name: 'Public link' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Create link' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Done' }))
    const warning = await screen.findByRole('alertdialog', { name: 'Close without copying the link?' })
    expect(onClose).not.toHaveBeenCalled()
    await userEvent.click(within(warning).getByRole('button', { name: 'Go back' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    const user = userEvent.setup()
    await user.click(button('Copy Public link'))
    expect(await navigator.clipboard.readText()).toContain('/s/')
    await userEvent.click(button('Done'))
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('can still be closed without copying', async () => {
    const onClose = vi.fn()
    renderUi(<ShareDialog items={[item]} onClose={onClose} />)
    await userEvent.click(screen.getByRole('tab', { name: 'Public link' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Create link' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Done' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Close anyway' }))
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('opens without a session, removes the secret from the address and keeps it out of all requests', async () => {
    const link = await createLink([item], null)
    const secret = link.split('#')[1] ?? ''
    const log = vi.spyOn(console, 'log')
    server.requests.length = 0
    const { router } = visit(link)
    expect(window.location.href).not.toContain('#')
    expect(await screen.findByRole('heading', { level: 1, name: 'report.txt' }, find)).toBeVisible()
    expect(await screen.findByText('quarterly numbers')).toBeVisible()
    expect(screen.getByRole('group', { name: 'Description from the sender' })).toHaveTextContent('Draft')
    expect(document.title).not.toContain('report.txt')
    expect(removeTemporaryDownloads).toHaveBeenCalled()

    await userEvent.click(button('Download'))
    expect(await screen.findByText('The file was decrypted, checked and saved.')).toBeVisible()
    expect(server.requests.length).toBeGreaterThan(1)
    expect(server.requests.every(({ url }) => url.startsWith('/api/v1/public/shares/'))).toBe(true)
    expect(JSON.stringify(server.requests)).not.toContain(secret)
    expect(JSON.stringify(router.state.location)).not.toContain(secret)
    expect(JSON.stringify(Object.entries(localStorage))).not.toContain(secret)
    expect(log).not.toHaveBeenCalled()
  })

  it('never previews active content', async () => {
    const node = await server.files.addFile('page.html', '<script>alert(1)</script>', null, { mime: 'text/html' })
    const html = await decryptNode(ada.vault, node)
    if (!html.readable) throw new Error('The test file is not readable')
    visit(await createLink([html], null))
    expect(await screen.findByText('There is no preview for this type of file.', undefined, find)).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Open' })).not.toBeInTheDocument()
    expect(server.sent('GET', /chunks/)).toHaveLength(0)
  })

  it('reports damaged content instead of saving it', async () => {
    const link = await createLink([item], null)
    server.tamper = (_path, answer) => {
      if (!(answer instanceof Uint8Array)) return answer
      const changed = answer.slice()
      changed[20] = (changed[20] ?? 0) ^ 1
      return changed
    }
    visit(link)
    await userEvent.click(await screen.findByRole('button', { name: 'Download' }, find))
    expect((await screen.findAllByText(/did not pass its security check/)).length).toBeGreaterThan(0)
    expect(screen.queryByText(/checked and saved/)).not.toBeInTheDocument()
    expect(saveBlob).not.toHaveBeenCalled()
  })

  it('explains an incomplete link without asking the server', async () => {
    const link = await createLink([item], null)
    server.requests.length = 0
    visit(link.slice(0, -5))
    expect(await screen.findByText('This link is incomplete', undefined, find)).toBeVisible()
    expect(server.requests).toHaveLength(0)
  })

  it('explains a wrong secret', async () => {
    const [link, other] = [await createLink([item], null), await createLink([item], null)]
    visit(`${link.split('#')[0] ?? ''}#${other.split('#')[1] ?? ''}`)
    expect(await screen.findByText('This link does not open the file', undefined, find)).toBeVisible()
  })

  it.each([
    ['revoked', () => server.shares.clear()],
    ['switched off', () => (server.settings.public_links_enabled = false)],
    ['expired', () => server.shares.forEach(({ request }) => (request.expires_at = Date.now() - 1))],
  ])('explains a link that was %s', async (_name, change) => {
    const link = await createLink([item], null)
    change()
    visit(link)
    expect(await screen.findByText('This link is no longer available', undefined, find)).toBeVisible()
  })

  it('creates a link with a password only when asked, and never sends the password', async () => {
    await openCreator()
    const protect = await screen.findByRole('switch', { name: 'Protect with a password' })
    expect(protect).not.toBeChecked()
    await userEvent.click(protect)
    const field = screen.getByLabelText(/^Link password/, { selector: 'input' })
    await userEvent.type(field, 'seven77')
    await userEvent.click(button('Create link'))
    expect(await screen.findByText('Use at least 8 characters.')).toBeVisible()
    expect(server.shares.size).toBe(0)
    await userEvent.type(field, '!')
    await userEvent.click(button('Create link'))
    expect(await screen.findByText(/Send the password separately/, undefined, find)).toBeVisible()
    const { password } = server.sent('POST', '/shares')[0]?.body as Api.CreateShareRequest
    expect(password?.kdf).toMatchObject({ alg: 'argon2id', m: 65536, t: 3 })
    expect(JSON.stringify(server.requests)).not.toContain('seven77')
  })

  it('makes a random password, shows it, and lets it be copied with the link', async () => {
    await openCreator()
    await userEvent.click(await screen.findByRole('switch', { name: 'Protect with a password' }))
    const field = screen.getByLabelText<HTMLInputElement>(/^Link password/, { selector: 'input' })
    await userEvent.click(button('Random password'))
    const first = field.value
    expect(first).toMatch(/^([a-z2-7]{4}-){3}[a-z2-7]{4}$/)
    expect(field).toHaveAttribute('type', 'text')
    await userEvent.click(button('Random password'))
    expect(field.value).not.toBe(first)
    const { value } = field
    await userEvent.click(button('Create link'))
    expect(await screen.findByRole('group', { name: 'Link password' }, find)).toHaveTextContent(value)
    expect(button('Copy Link password')).toBeVisible()
    expect(JSON.stringify(server.requests)).not.toContain(value)
  })

  it('opens a link with a password after a wrong attempt, and renews its access by itself', async () => {
    const link = await createLink([item], null, { password: 'eight ch' })
    server.requests.length = 0
    visit(link)
    const field = await screen.findByLabelText(/^Link password/, { selector: 'input' }, find)
    expect(screen.queryByText('report.txt')).not.toBeInTheDocument()
    await userEvent.type(field, 'wrong one')
    await userEvent.click(button('Unlock'))
    expect(await screen.findByText('This password is not correct. Check it and try again.', undefined, find)).toBeVisible()
    await userEvent.clear(field)
    await userEvent.type(field, 'eight ch')
    await userEvent.click(button('Unlock'))
    expect(await screen.findByRole('heading', { level: 1, name: 'report.txt' }, find)).toBeVisible()
    expect(await screen.findByText('quarterly numbers')).toBeVisible()

    server.linkAccess = 'second-access'
    await userEvent.click(button('Download'))
    expect(await screen.findByText('The file was decrypted, checked and saved.', undefined, find)).toBeVisible()
    const sent = JSON.stringify(server.requests)
    for (const secret of ['eight ch', 'wrong one', link.split('#')[1] ?? '']) expect(sent).not.toContain(secret)
  })

  it('does not accept a server that drops the password', async () => {
    const link = await createLink([item], null, { password: 'eight ch' })
    server.shares.forEach(({ request }) => delete request.password)
    visit(link)
    expect(await screen.findByText('This link does not open the file', undefined, find)).toBeVisible()
  })

  it('offers only what the policy of the server allows', async () => {
    server.settings.max_link_ttl_days = 3
    await openCreator()
    await userEvent.click(await screen.findByRole('combobox', { name: 'Expires' }))
    const options = (await screen.findAllByRole('option')).map((option) => option.textContent)
    expect(options).toEqual(['In 1 day', 'In 3 days (longest allowed)', 'On a date'])
  })

  it('says that links are switched off, also when that happens while the dialog is open', async () => {
    await openCreator()
    await screen.findByRole('button', { name: 'Create link' })
    server.settings.public_links_enabled = false
    await userEvent.click(button('Create link'))
    expect(await screen.findByText('This server no longer allows public links.')).toBeVisible()
    expect(await screen.findByText(/Public links are switched off on this server/)).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Create link' })).not.toBeInTheDocument()
  })
})
