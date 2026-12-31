import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it } from 'vitest'
import { ShareDialog } from '@/components/sharing/ShareDialog'
import { decryptNode, type FileItem } from '@/features/files/item'
import { nodeStore } from '@/features/files/nodeStore'
import type * as Api from '@/services/api/types'
import { generateNodeKey, generateVaultKey, sealNodeKey, toBase64Url } from '@/services/crypto'
import { setVault } from '@/services/vault/session'
import { renderUi } from '@/test/utils'
import { collectItems } from './collectItems'
import { findRecipient, shareWithUser } from './createShare'
import { loadIncomingShares, loadSharedItems } from './incomingShares'
import { shareUpdater } from './shareUpdates'
import { createAccount, FakeShareServer } from './testing/fakeShareServer'
import { renderAs } from './testing/renderAs'

const [ada, bob] = await Promise.all([createAccount('ada', 'a'), createAccount('bob', 'b')])
const { signal } = new AbortController()
const find = { timeout: 10_000 }

let server: FakeShareServer
let folder: FileItem

beforeEach(async () => {
  server = new FakeShareServer(ada, bob).install()
  setVault(ada.vault)
  folder = await decryptNode(ada.vault, await server.files.addFolder('Project'))
  await server.files.addFile('one.txt', 'one', folder.id)
})

async function shareFolder(updates = true) {
  const { items } = await collectItems([folder])
  return shareWithUser(items, await findRecipient('bob'), null, updates)
}

const namesForBob = () =>
  server.as(bob, async () => {
    const [entry] = await loadIncomingShares(bob.vault, signal)
    if (!entry) return []
    const entries = await loadSharedItems(bob.vault, entry.share, signal)
    return typeof entries === 'string' ? [entries] : entries.map(({ item }) => item.label).sort()
  })

const sentItems = () => server.sent('POST', /\/items$/).flatMap(({ body }) => (body as { items: Api.SharedKey[] }).items)

it('offers to share new files of a folder, off by default and not for single files', async () => {
  const file = await decryptNode(ada.vault, await server.files.addFile('single.txt', 'x'))
  const { unmount } = renderUi(<ShareDialog items={[file]} onClose={() => undefined} />)
  await userEvent.click(screen.getByRole('tab', { name: 'Public link' }))
  await screen.findByRole('switch', { name: 'Protect with a password' })
  expect(screen.queryByRole('switch', { name: /new files/ })).not.toBeInTheDocument()
  unmount()

  renderUi(<ShareDialog items={[folder]} onClose={() => undefined} />)
  await userEvent.click(await screen.findByRole('tab', { name: 'Public link' }))
  const option = await screen.findByRole('switch', { name: 'Also share new files added to this folder' })
  expect(option).not.toBeChecked()
  await userEvent.click(option)
  expect(screen.getByText('1 file. Anyone with the link can view and download.')).toBeVisible()
  await userEvent.click(await screen.findByRole('button', { name: 'Create link' }))
  await waitFor(() => expect(server.shares.size).toBe(1))
  expect(server.sent('POST', '/shares')[0]?.body).toMatchObject({ type: 'link', vault_version: 1, owner_envelope: expect.any(String) as string })
})

it('shares what other programs added when the owner opens Pavilion, and names it', async () => {
  await shareFolder()
  const inner = await server.files.addFolder('Inner', folder.id)
  await server.files.addFile('two.txt', 'two', inner.id)
  expect(await namesForBob()).toEqual(['Project', 'one.txt'])

  renderAs(ada, '/shared?view=by-me')
  expect(await screen.findByText('Now also shared (bob): Inner and 1 more', undefined, find)).toBeVisible()
  expect(await namesForBob()).toEqual(['Inner', 'Project', 'one.txt', 'two.txt'])
  expect(await screen.findByText('New files are shared too.')).toBeVisible()
})

it('shares what the owner adds and moves in this browser', async () => {
  await shareFolder()
  const loose = await decryptNode(ada.vault, await server.files.addFile('loose.txt', 'x'))
  renderAs(ada, '/shared?view=by-me')
  expect(await screen.findByText('New files are shared too.', undefined, find)).toBeVisible()
  await waitFor(() => expect(shareUpdater.getState().size).toBe(1))
  const moved = { ...loose.node, parent_id: folder.id }
  server.files.nodes.set(loose.id, moved)
  await nodeStore.apply([await server.files.addFolder('New', folder.id), moved])
  expect(await screen.findByText(/^Now also shared \(bob\):/, undefined, find)).toBeVisible()
  expect(sentItems()).toHaveLength(2)
  expect(await namesForBob()).toEqual(['New', 'Project', 'loose.txt', 'one.txt'])
})

it('does nothing for shares without this option', async () => {
  await shareFolder(false)
  await server.files.addFile('two.txt', 'two', folder.id)
  expect(await shareUpdater.run()).toEqual({ added: [], incomplete: [] })
  expect(sentItems()).toEqual([])
  expect(await namesForBob()).toEqual(['Project', 'one.txt'])
})

it('says how many items a full share leaves out', async () => {
  await shareFolder()
  server.maxShareItems = 3
  for (const name of ['two.txt', 'three.txt', 'four.txt']) await server.files.addFile(name, 'x', folder.id)
  renderAs(ada, '/shared?view=by-me')
  expect(await screen.findByText(/^2 new items were not shared \(bob\)\./, undefined, find)).toBeVisible()
  const list = await screen.findByRole('table', { name: 'Shared by me' })
  expect(within(list).getByText('2 items are not shared. A share can hold 2000 files and folders.')).toBeVisible()
  expect(server.shares.values().next().value?.request.items).toHaveLength(3)
})

it('can be turned off, which keeps what is shared', async () => {
  await shareFolder()
  renderAs(ada, '/shared?view=by-me')
  await userEvent.click(await screen.findByRole('button', { name: 'Stop sharing new files, bob' }, find))
  const dialog = await screen.findByRole('alertdialog', { name: 'Stop sharing new files?' })
  await userEvent.click(within(dialog).getByRole('button', { name: 'Stop sharing new files' }))
  await waitFor(() => expect(screen.queryByText('New files are shared too.')).not.toBeInTheDocument())
  await server.files.addFile('two.txt', 'two', folder.id)
  await shareUpdater.run()
  expect(await namesForBob()).toEqual(['Project', 'one.txt'])
})

it('seals nothing for a share that this account did not create', async () => {
  await shareFolder()
  await server.files.addFile('two.txt', 'two', folder.id)
  const share = server.shares.values().next().value
  if (!share?.request.owner_envelope) throw new Error('Missing share')
  const own = share.request.owner_envelope
  server.tamper = (path, answer) =>
    path === '/shares/incomplete'
      ? { shares: (answer as Api.IncompleteSharesResponse).shares.map((entry) => ({ ...entry, id: 'f'.repeat(32), owner_envelope: own })) }
      : answer
  await shareUpdater.run()
  expect(sentItems()).toEqual([])
})

it('leaves out an item that cannot be opened and shares the others', async () => {
  await shareFolder()
  const damaged = await server.files.addFile('damaged.txt', 'x', folder.id)
  const foreign = toBase64Url(await sealNodeKey(generateVaultKey(), generateNodeKey(), ada.id, damaged.id))
  server.files.nodes.set(damaged.id, { ...damaged, key_envelope: foreign })
  const good = await server.files.addFile('good.txt', 'x', folder.id)
  const { added, incomplete } = await shareUpdater.run()
  expect(added).toMatchObject([{ count: 1, name: 'good.txt' }])
  expect(incomplete).toMatchObject([{ missing: 1 }])
  expect(sentItems().map(({ node_id }) => node_id)).toEqual([good.id])
})
