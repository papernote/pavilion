import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, onTestFinished, vi } from 'vitest'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import { captureSharedFiles } from '@/features/uploads/sharedFiles'
import { openTestVault, renderUi } from '@/test/utils'
import { SharedFilesDialog } from './SharedFilesDialog'

it('requests shared files once and uploads them only after a folder was chosen', async () => {
  const postMessage = vi.fn()
  const serviceWorker = Object.assign(new EventTarget(), { controller: { postMessage }, startMessages: vi.fn() })
  Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: serviceWorker })
  onTestFinished(() => void Reflect.deleteProperty(navigator, 'serviceWorker'))
  window.history.replaceState(null, '', '/files?shared')
  captureSharedFiles()
  captureSharedFiles()
  expect(postMessage).toHaveBeenCalledExactlyOnceWith('share-ready')
  expect(window.location.search).toBe('')

  openTestVault()
  const server = new FakeFileServer().install()
  renderUi(<SharedFilesDialog />)
  expect(screen.queryByRole('dialog')).toBeNull()
  // Missing in jsdom.
  const sharedFiles = [Object.assign(new File(['x'], 'photo.jpg', { lastModified: 1 }), { webkitRelativePath: '' })]
  act(() => void serviceWorker.dispatchEvent(new MessageEvent('message', { data: { sharedFiles } })))
  expect(await screen.findByRole('dialog', { name: 'Upload 1 shared file' })).toBeVisible()
  expect(server.nodes.size).toBe(0)
  await waitFor(() => expect(screen.getByRole('button', { name: 'Upload here' })).toBeEnabled())
  await userEvent.click(screen.getByRole('button', { name: 'Upload here' }))
  await waitFor(() => expect(server.nodes.size).toBe(1))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
})
