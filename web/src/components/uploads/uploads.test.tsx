import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useSyncExternalStore } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import { type UploadItem, uploadQueue } from '@/features/uploads/uploadQueue'
import { openTestVault, renderUi, wrapUi } from '@/test/utils'
import { ConflictDialog } from './ConflictDialog'
import { TransferPanel } from './TransferPanel'

function Host() {
  const uploads = useSyncExternalStore(uploadQueue.subscribe, uploadQueue.getSnapshot)
  return (
    <>
      <ConflictDialog uploads={uploads} />
      <TransferPanel uploads={uploads} downloads={[]} />
    </>
  )
}

const NAMES = ['a', 'b', 'c', 'd']
const GUARD = 700
const pause = (time: number) => act(() => new Promise((resolve) => setTimeout(resolve, time)))
const button = (name: string) => screen.getByRole('button', { name })
const statuses = () => uploadQueue.getSnapshot().map(({ name, status }) => `${name}:${status}`)

const add = (...names: string[]) => {
  const files = names.map((name) => ({ file: new File([name], name, { lastModified: 1 }), path: [] }))
  return act(() => uploadQueue.add({ files, folders: [], unreadable: 0 }, null))
}

afterEach(() => vi.useRealTimers())

beforeEach(async () => {
  openTestVault()
  const server = new FakeFileServer().install()
  for (const name of NAMES) await server.addFile(name, 'old')
})

it('asks anew for every batch and shows skipped files as not uploaded', async () => {
  renderUi(<Host />)
  await add('a', 'b')
  await userEvent.click(await screen.findByRole('checkbox'))
  await pause(GUARD)
  await userEvent.click(button('Skip'))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(statuses()).toEqual(['a:skipped', 'b:skipped'])
  expect(screen.getByText('Transfers finished, 2 skipped')).toBeInTheDocument()
  await add('c', 'd')
  expect(await screen.findByRole('checkbox')).not.toBeChecked()
}, 20_000)

it('ignores a quick second click and never answers for all with Escape', async () => {
  renderUi(<Host />)
  await add('a', 'b', 'c')
  await screen.findByText(/already exists/)
  await pause(GUARD)
  await userEvent.click(button('Replace'))
  await screen.findByRole('heading', { name: '"b" already exists' })
  await userEvent.click(button('Replace'))
  await pause(100)
  expect(statuses().filter((status) => status.endsWith(':conflict'))).toEqual(['b:conflict', 'c:conflict'])
  await pause(GUARD)
  await userEvent.click(screen.getByRole('checkbox'))
  await userEvent.keyboard('{Escape}')
  await waitFor(() => expect(statuses()).toEqual(['a:done', 'b:skipped', 'c:conflict']))
}, 20_000)

const item = (id: string, status: UploadItem['status']): UploadItem => ({
  id, batch: 'batch', name: `${id}.pdf`, size: 100, modified: 0, sent: 0, status, waiting: false, error: null, conflict: null, replaced: false, background: false,
})
const advance = (time: number) =>
  act(() => {
    vi.advanceTimersByTime(time)
  })

it('disappears 8 seconds after everything succeeded', () => {
  vi.useFakeTimers()
  const clear = vi.spyOn(uploadQueue, 'clearFinished').mockImplementation(() => undefined)
  const { rerender } = renderUi(<TransferPanel uploads={[item('a', 'done'), item('b', 'uploading')]} downloads={[]} />)
  advance(60_000)
  expect(clear).not.toHaveBeenCalled()

  rerender(wrapUi(<TransferPanel uploads={[item('a', 'done'), item('b', 'done')]} downloads={[]} />))
  advance(7_900)
  expect(clear).not.toHaveBeenCalled()
  advance(200)
  expect(clear).toHaveBeenCalledOnce()
})

it.each(['failed', 'interrupted'] as const)('stays while a transfer is %s', (status) => {
  vi.useFakeTimers()
  const clear = vi.spyOn(uploadQueue, 'clearFinished').mockImplementation(() => undefined)
  renderUi(<TransferPanel uploads={[item('a', 'done'), item('b', status)]} downloads={[]} />)
  advance(60_000)
  expect(clear).not.toHaveBeenCalled()
  expect(screen.getByText('b.pdf')).toBeInTheDocument()
})
