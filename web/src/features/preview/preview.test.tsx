import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { PreviewContent } from '@/components/preview/PreviewContent'
import type { ReadableItem } from '@/features/files/item'
import { nodeStore } from '@/features/files/nodeStore'
import { remoteFile, type RemoteFile } from '@/features/files/remoteFile'
import { damageByte, FakeFileServer } from '@/features/files/testing/fakeFileServer'
import type { Bytes } from '@/services/crypto'
import { openTestVault, renderUi } from '@/test/utils'
import { previewLimits, previewSupport } from './loadPreview'

interface Preview {
  item: ReadableItem
  file: RemoteFile
}

let server: FakeFileServer
let blobs: Blob[]
let revoke: ReturnType<typeof vi.spyOn>

beforeEach(() => {
  openTestVault()
  server = new FakeFileServer().install()
  blobs = []
  vi.spyOn(URL, 'createObjectURL').mockImplementation((blob) => `blob:test/${blobs.push(blob as Blob)}`)
  revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined)
})

async function make(name: string, mime: string, data: string | Bytes = 'data'): Promise<Preview> {
  const [item] = await nodeStore.decrypt([await server.addFile(name, data, null, { mime })])
  const file = item?.readable ? remoteFile(item) : null
  if (!item?.readable || !file) throw new Error('Unreadable')
  return { item, file }
}

const chunkRequests = () => server.count('GET', /chunks/)

function Switcher({ previews }: { previews: Preview[] }) {
  const [index, setIndex] = useState(0)
  const current = previews[index]
  return (
    <>
      <button onClick={() => setIndex(index + 1)}>Next</button>
      {current && <PreviewContent {...current} size="panel" />}
    </>
  )
}

describe('preview', () => {
  it.each([
    ['page.html', 'text/html'],
    ['image.svg', 'image/svg+xml'],
    ['data.xml', 'application/xml'],
    ['page.xhtml', 'application/xhtml+xml'],
    ['report.docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'],
    ['archive.zip', 'application/zip'],
  ])('shows only facts for %s and downloads nothing', async (name, mime) => {
    renderUi(<PreviewContent {...await make(name, mime)} size="viewer" />)
    expect(screen.getByText('There is no preview for this type of file.')).toBeVisible()
    expect(chunkRequests()).toBe(0)
    expect(blobs).toEqual([])
  })

  it('gives an image a blob of its allowed type and revokes it', async () => {
    const { unmount } = renderUi(<PreviewContent {...await make('a.png', 'image/png; x=y')} size="panel" />)
    expect(await screen.findByRole('img', { name: 'a.png' })).toHaveAttribute('src', 'blob:test/1')
    expect(blobs[0]?.type).toBe('image/png')
    unmount()
    expect(revoke).toHaveBeenCalledWith('blob:test/1')
  })

  it('shows markup in text files as text', async () => {
    const { container } = renderUi(<PreviewContent {...await make('a.txt', 'text/plain', '<img src=x onerror=alert(1)>')} size="panel" />)
    expect(await screen.findByText('<img src=x onerror=alert(1)>')).toBeVisible()
    expect(container.querySelector('img')).toBeNull()
  })

  it('reads only the first chunk of a long text', async () => {
    renderUi(<PreviewContent {...await make('a.log', 'text/plain', 'x'.repeat(65536 * 3))} size="panel" />)
    expect(await screen.findByText(/Only the beginning/)).toBeVisible()
    expect(chunkRequests()).toBe(1)
  })

  it('shows no image whose content fails verification', async () => {
    const preview = await make('a.png', 'image/png')
    damageByte(server.chunks.get(preview.file.content.contentId)?.get(0), 13)
    renderUi(<PreviewContent {...preview} size="panel" />)
    expect(await screen.findByText(/security check/)).toBeVisible()
    expect(blobs).toEqual([])
  })

  it('aborts and ignores a preview when another file is selected', async () => {
    const [first, second] = [await make('a.png', 'image/png'), await make('b.png', 'image/png')]
    let release: () => void = () => undefined
    server.before = ({ path }) =>
      path.includes(first.file.content.contentId)
        ? new Promise((resolve) => {
            release = resolve
          })
        : undefined
    renderUi(<Switcher previews={[first, second]} />)
    await waitFor(() => expect(chunkRequests()).toBe(1))
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('img', { name: 'b.png' })).toBeVisible()
    release()
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(blobs).toHaveLength(1)
    expect(screen.queryByRole('img', { name: 'a.png' })).not.toBeInTheDocument()
  })

  it('limits the size by type and place, but not for text', async () => {
    const { file } = await make('a.png', 'image/png')
    const large = { ...file, size: previewLimits.panel.image + 1 }
    expect(previewSupport(large, 'panel')).toEqual({ kind: null, reason: 'size' })
    expect(previewSupport(large, 'viewer')).toEqual({ kind: 'image' })
    expect(previewSupport({ ...file, mime: 'text/plain', size: 1e12 }, 'panel')).toEqual({ kind: 'text' })
  })
})
