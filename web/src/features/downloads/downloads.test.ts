import { crc32 } from 'hash-wasm'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { UserError } from '@/features/files/errors'
import { nodeStore } from '@/features/files/nodeStore'
import { remoteFile, type RemoteFile } from '@/features/files/remoteFile'
import { damageByte, FakeFileServer } from '@/features/files/testing/fakeFileServer'
import type { Node } from '@/services/api/types'
import { type Bytes, contentLayout, encryptChunk, toHex } from '@/services/crypto'
import { setVault } from '@/services/vault/session'
import { openTestVault } from '@/test/utils'
import { retryDefaults } from '@/utils/retry'
import { DownloadQueue } from './downloadQueue'
import { ReadAhead } from './readAhead'
import { DIRECT_LIMIT } from './targets'
import { OFFER_LIFETIME, withTemporaryFile } from './temporaryFiles'

const CHUNK = 65536
const data: Bytes = Uint8Array.from({ length: CHUNK * 2 + 9 }, (_, index) => index % 251)

let server: FakeFileServer
let queue: DownloadQueue
let saved: { name: string; blob: Blob }[]

beforeEach(() => {
  retryDefaults.baseDelay = 1
  openTestVault()
  server = new FakeFileServer().install()
  queue = new DownloadQueue()
  saved = []
  const blobs = new Map<string, Blob>()
  vi.spyOn(URL, 'createObjectURL').mockImplementation((blob) => {
    const url = `blob:test/${blobs.size}`
    blobs.set(url, blob as Blob)
    return url
  })
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    saved.push({ name: this.download, blob: blobs.get(this.href) as Blob })
  })
})

async function open(node: Node): Promise<RemoteFile> {
  const [item] = await nodeStore.decrypt([node])
  const file = item?.readable ? remoteFile(item) : null
  if (!file) throw new Error('No content')
  return file
}

const settled = (status: 'done' | 'failed') => expect.poll(() => queue.getSnapshot()[0]?.status, { timeout: 5000 }).toBe(status)
const records = (node: Node) => server.chunks.get(node.content?.id ?? '') as Map<number, Bytes>

function fakeHandle() {
  const parts: Bytes[] = []
  const writable = {
    write: vi.fn((part: Bytes) => {
      parts.push(part.slice())
      return Promise.resolve()
    }),
    close: vi.fn(() => Promise.resolve()),
    abort: vi.fn(() => Promise.resolve()),
  }
  const remove = vi.fn(() => Promise.resolve())
  const handle = {
    createWritable: () => Promise.resolve(writable),
    getFile: () => Promise.resolve(new File([], 'empty')),
    remove,
  }
  const picker = vi.fn(() => Promise.resolve(handle))
  vi.stubGlobal('showSaveFilePicker', picker)
  return { parts, writable, remove, picker }
}

/** Follows the central directory and checks every checksum. */
async function readZip(bytes: Bytes): Promise<Record<string, string>> {
  const view = new DataView(bytes.buffer)
  const end = bytes.length - 22
  const found: Record<string, string> = {}
  let at = view.getUint32(end + 16, true)
  for (let left = view.getUint16(end + 10, true); left > 0; left--) {
    const [size, nameLength] = [view.getUint32(at + 24, true), view.getUint16(at + 28, true)]
    const start = view.getUint32(at + 42, true) + 30 + nameLength
    const content = bytes.slice(start, start + size)
    expect(parseInt(await crc32(content), 16)).toBe(view.getUint32(at + 16, true))
    found[new TextDecoder().decode(bytes.subarray(at + 46, at + 46 + nameLength))] = toHex(content)
    at += 46 + nameLength + view.getUint16(at + 30, true)
  }
  expect(at).toBe(end)
  return found
}

describe('downloads', () => {
  it('offers a verified file with a safe name and a generic type', async () => {
    server.fail('GET', /chunks\/1$/, 'network')
    const node = await server.addFile('evil\u202E/..html', data, null, { mime: 'text/html' })
    await queue.startFile(await open(node))
    await settled('done')
    expect(saved).toHaveLength(1)
    expect(saved[0]?.name).not.toContain('/')
    expect(saved[0]?.blob.type).toBe('application/octet-stream')
    expect(toHex(new Uint8Array(await (saved[0]?.blob as Blob).arrayBuffer()))).toBe(toHex(data))
  })

  it('never offers a file with a damaged, missing or reordered chunk', async () => {
    const damage: ((chunks: Map<number, Bytes>) => void)[] = [
      (chunks) => damageByte(chunks.get(1), 40),
      (chunks) => chunks.delete(2),
      (chunks) => {
        const [first, second] = [chunks.get(0), chunks.get(1)]
        if (first && second) chunks.set(0, second).set(1, first)
      },
    ]
    for (const apply of damage) {
      queue = new DownloadQueue()
      const node = await server.addFile('a.bin', data)
      apply(records(node))
      await queue.startFile(await open(node))
      await settled('failed')
    }
    expect(saved).toEqual([])
  })

  it('never offers a file whose chunks open but do not match the root', async () => {
    const node = await server.addFile('a.bin', data)
    const file = await open(node)
    const layout = contentLayout(file.content.contentId, data.length, CHUNK)
    const { record } = await encryptChunk(await file.openKey(), layout, 0, new Uint8Array(CHUNK))
    records(node).set(0, record)
    await queue.startFile(file)
    await settled('failed')
    expect(queue.getSnapshot()[0]?.error).toContain('security check')
    expect(saved).toEqual([])
  })

  it('explains contents that the server has lost', async () => {
    server.fail('GET', /chunks\/1$/, { status: 410, code: 'gone' })
    await queue.startFile(await open(await server.addFile('a.bin', data)))
    await settled('failed')
    expect(queue.getSnapshot()[0]?.error).toContain('missing on the server')
    expect(saved).toEqual([])
  })

  it('streams large files to disk and closes the file only after verification', async () => {
    const { parts, writable, picker } = fakeHandle()
    const file = await open(await server.addFile('a.bin', data))
    await queue.startFile({ ...file, size: DIRECT_LIMIT + 1 })
    await settled('done')
    expect(picker).toHaveBeenCalledWith({ suggestedName: 'a.bin' })
    expect(parts.map((part) => part.length)).toEqual([CHUNK, CHUNK, 9])
    expect(writable.close).toHaveBeenCalledOnce()
    expect(saved).toEqual([])
  })

  it('discards what was streamed when the last check fails', async () => {
    const { writable, remove } = fakeHandle()
    const node = await server.addFile('a.bin', data)
    damageByte(records(node).get(2), 20)
    await queue.startFile({ ...(await open(node)), size: DIRECT_LIMIT + 1 })
    await settled('failed')
    expect(writable.write).toHaveBeenCalled()
    expect(writable.close).not.toHaveBeenCalled()
    expect(writable.abort).toHaveBeenCalled()
    expect(remove).toHaveBeenCalledOnce()
  })

  it('never lets two downloads write to the same local file', async () => {
    const disk = new Map<string, string>()
    const folder = {
      getFileHandle: (name: string, options?: { create: boolean }) => {
        if (!disk.has(name) && !options?.create) return Promise.reject(new DOMException('', 'NotFoundError'))
        disk.set(name, disk.get(name) ?? '')
        let written = ''
        return Promise.resolve({
          createWritable: () =>
            Promise.resolve({
              write: (part: Bytes) => Promise.resolve(void (written += new TextDecoder().decode(part))),
              close: () => Promise.resolve(void disk.set(name, written)),
              abort: () => Promise.resolve(),
            }),
        })
      },
      getDirectoryHandle: () => Promise.resolve(folder),
      removeEntry: (name: string) => Promise.resolve(void disk.delete(name)),
    }
    vi.stubGlobal('showDirectoryPicker', () => Promise.resolve(folder))
    const [first, second] = [await server.addFolder('A'), await server.addFolder('B')]
    await server.addFile('report.pdf', 'ONE', first.id)
    await server.addFile('report.pdf', 'TWO', second.id)
    await Promise.all([first, second].map(async (node) => queue.start(await nodeStore.decrypt([node]))))
    await expect.poll(() => queue.getSnapshot().map(({ status }) => status)).toEqual(['done', 'done'])
    expect([...disk.keys()].sort()).toEqual(['report (1).pdf', 'report.pdf'])
    expect([...disk.values()].sort()).toEqual(['ONE', 'TWO'])
  })

  it('packs a selection with folders into one ZIP file that other programs open', async () => {
    const folder = await server.addFolder('Zdjęcia')
    const inner = await server.addFolder('inner', folder.id)
    await server.addFolder('empty', folder.id)
    await server.addFile('a.bin', data, inner.id)
    await server.addFile('A.bin', 'same name on many systems', inner.id)
    const file = await server.addFile('..\u202E/notes.txt', 'hello')
    const nested = await server.addFile('nested.txt', '', folder.id)
    expect(await queue.startZip(await nodeStore.decrypt([folder, file, nested]))).toBe(0)
    await settled('done')
    expect(saved).toHaveLength(1)
    expect(saved[0]?.name).toBe('Pavilion files.zip')
    const bytes = new Uint8Array(await (saved[0]?.blob as Blob).arrayBuffer())
    expect(bytes.length).toBe(queue.getSnapshot()[0]?.size)

    const text = (value: string) => toHex(new TextEncoder().encode(value))
    expect(await readZip(bytes)).toEqual({
      'Zdjęcia/': '',
      'Zdjęcia/inner/': '',
      'Zdjęcia/inner/a.bin': toHex(data),
      'Zdjęcia/inner/A (1).bin': text('same name on many systems'),
      'Zdjęcia/empty/': '',
      'Zdjęcia/nested.txt': '',
      '.._notes.txt': text('hello'),
    })
  })

  it('offers no ZIP file when one file inside is damaged, and names it', async () => {
    const folder = await server.addFolder('Folder')
    await server.addFile('good.txt', 'good', folder.id)
    damageByte(records(await server.addFile('bad.bin', data, folder.id)).get(2), 20)
    await queue.startZip(await nodeStore.decrypt([folder]))
    await settled('failed')
    expect(queue.getSnapshot()[0]).toMatchObject({ name: 'Folder.zip', error: expect.stringMatching(/bad\.bin.*security check/) as string })
    expect(saved).toEqual([])
  })

  it('stops requests when canceled and does nothing when the dialog is closed', async () => {
    server.before = ({ path }) => (path.includes('/chunks/') ? new Promise(() => undefined) : undefined)
    const file = await open(await server.addFile('a.bin', data))
    await queue.startFile(file)
    await expect.poll(() => server.count('GET', /chunks/)).toBe(3)
    queue.cancel(queue.getSnapshot()[0]?.id ?? '')
    await expect.poll(() => queue.getSnapshot()).toEqual([])
    expect(saved).toEqual([])

    vi.stubGlobal('showSaveFilePicker', () => Promise.reject(new DOMException('Closed', 'AbortError')))
    await queue.startFile({ ...file, size: DIRECT_LIMIT + 1 })
    expect(queue.getSnapshot()).toEqual([])
  })
})

describe('reading ahead for a ZIP file', () => {
  const COUNT = 30
  let folder: Node
  let nodes: Node[]
  /** Chunk requests in the order they arrived; each waits until it is let through. */
  let held: { path: string; pass: () => void }[]
  let most: number

  beforeEach(async () => {
    folder = await server.addFolder('Folder')
    nodes = []
    for (let index = 0; index < COUNT; index++) nodes.push(await server.addFile(`f${index}.txt`, `text ${index}`, folder.id))
    held = []
    most = 0
  })

  const hold = () => {
    let running = 0
    server.before = ({ path }) => {
      if (!path.includes('/chunks/')) return
      most = Math.max(most, ++running)
      return new Promise((resolve) => {
        held.push({ path, pass: () => { running--; resolve() } })
      })
    }
  }

  const start = async () => queue.startZip(await nodeStore.decrypt([folder]))
  const requests = () => server.count('GET', /chunks/)

  it('asks for at most 6 records at once and keeps the order whatever arrives first', async () => {
    hold()
    await start()
    await expect.poll(() => held.length).toBe(6)
    while (queue.getSnapshot()[0]?.status !== 'done') {
      held.pop()?.pass()
      await new Promise((resolve) => setTimeout(resolve))
    }
    expect(most).toBe(6)
    expect(requests()).toBe(COUNT)
    const content = await readZip(new Uint8Array(await (saved[0]?.blob as Blob).arrayBuffer()))
    expect(Object.keys(content)).toEqual(['Folder/', ...nodes.map((_, index) => `Folder/f${index}.txt`)])
    expect(Object.values(content).slice(1)).toEqual(nodes.map((_, index) => toHex(new TextEncoder().encode(`text ${index}`))))
  })

  it('stops all requests when it is canceled or the files are locked', async () => {
    for (const end of [() => queue.cancel(queue.getSnapshot()[0]?.id ?? ''), () => setVault(null)]) {
      openTestVault()
      hold()
      const before = requests()
      await start()
      await expect.poll(requests).toBe(before + 6)
      end()
      held.splice(0).forEach(({ pass }) => pass())
      await expect.poll(() => queue.getSnapshot()).toEqual([])
      await new Promise((resolve) => setTimeout(resolve, 50))
      expect(requests()).toBe(before + 6)
    }
    expect(saved).toEqual([])
  })

  it('names the damaged file, not the one that is written meanwhile, and stops', async () => {
    damageByte(records(nodes[3] as Node).get(0), 20)
    hold()
    await start()
    await expect.poll(() => held.length).toBe(6)
    for (const { path, pass } of held.slice(0, 4)) {
      expect(nodes.slice(0, 4).some(({ id }) => path.includes(id))).toBe(true)
      pass()
    }
    await settled('failed')
    expect(queue.getSnapshot()[0]?.error).toMatch(/f3\.txt.*security check/)
    held.forEach(({ pass }) => pass())
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(requests()).toBeLessThanOrEqual(10)
    expect(saved).toEqual([])
  })

  it('asks again for records that failed while they were fetched ahead', async () => {
    server.fail('GET', new RegExp(`${nodes[4]?.id}.*chunks`), 'network', 2)
    server.fail('GET', new RegExp(`${nodes[9]?.id}.*chunks`), { status: 429, code: 'rate_limited' }, 8)
    await start()
    await settled('done')
    expect(requests()).toBe(COUNT + 10)
  })

  it('fetches every record of large and small files once', async () => {
    const chunks: Bytes = Uint8Array.from({ length: CHUNK * 7 + 5 }, (_, index) => index % 253)
    const big = await server.addFile('big.bin', chunks, folder.id)
    await start()
    await settled('done')
    expect(requests()).toBe(COUNT + 8)
    expect(server.count('GET', new RegExp(`${big.id}.*chunks`))).toBe(8)
    const content = await readZip(new Uint8Array(await (saved[0]?.blob as Blob).arrayBuffer()))
    expect(content['Folder/big.bin']).toBe(toHex(chunks))
  })

  it('holds at most 16 MiB of records, also for several archives', async () => {
    const MIB = 1024 * 1024
    const asked: string[] = []
    const large = (name: string, index: number): RemoteFile => ({
      name: `${name}${index}`,
      mime: undefined,
      size: 4 * MIB,
      content: { contentId: 'c'.repeat(32), manifestEnvelope: new Uint8Array(0), chunkSize: 4 * MIB, chunkCount: 1 },
      openKey: () => Promise.reject(new Error('Not used')),
      fetchChunk: () => {
        asked.push(`${name}${index}`)
        return Promise.resolve(new Uint8Array(1))
      },
    })
    const files = (name: string) => Array.from({ length: 10 }, (_, index) => large(name, index))
    const stop = new AbortController()
    const [first, second] = [new ReadAhead(files('a'), stop.signal), new ReadAhead(files('b'), stop.signal)]
    const opened = first.open(0)
    second.open(0)
    await new Promise((resolve) => setTimeout(resolve, 20))
    // The overhead of the records leaves room for three of them.
    expect(asked).toEqual(['a0', 'a1', 'a2'])
    await opened.fetchChunk(0, stop.signal)
    await expect.poll(() => asked.slice(3)).toEqual(['a3'])
    await first.open(1).fetchChunk(0, stop.signal)
    await expect.poll(() => asked.slice(4)).toEqual(['a4'])
    stop.abort()
    first.close()
    const next = new AbortController()
    new ReadAhead(files('c'), next.signal).open(0)
    await expect.poll(() => asked.slice(5)).toEqual(['c0', 'c1', 'c2'])
    next.abort()
  })
})

describe('locking a vault', () => {
  const safeId = 'a'.repeat(32)

  it('shortens the life of temporary files, even when their downloads left the list', async () => {
    const removeEntry = vi.fn(() => Promise.resolve())
    const folder = { getFileHandle: () => Promise.resolve({}), removeEntry }
    const getDirectory = () => Promise.resolve({ getDirectoryHandle: () => Promise.resolve(folder) })
    Object.defineProperty(navigator, 'storage', { configurable: true, value: { getDirectory } })
    vi.useFakeTimers()
    try {
      await withTemporaryFile('decrypted', () => Promise.resolve())
      queue.forget(safeId)
      await vi.advanceTimersByTimeAsync(OFFER_LIFETIME - 1)
      expect(removeEntry).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(1)
      expect(removeEntry).toHaveBeenCalledExactlyOnceWith('decrypted')
    } finally {
      vi.useRealTimers()
      Reflect.deleteProperty(navigator, 'storage')
    }
  })

  it('refuses a file whose vault was locked while the save dialog was open', async () => {
    const { picker, writable, remove } = fakeHandle()
    const file = { ...(await open(await server.addFile('a.bin', data))), size: DIRECT_LIMIT + 1, safeId }
    const choose = picker.getMockImplementation()
    picker.mockImplementation(() => {
      queue.forget(safeId)
      return choose?.() ?? Promise.reject(new Error('No picker'))
    })
    await expect(queue.startFile(file)).rejects.toThrow(UserError)
    expect(writable.close).not.toHaveBeenCalled()
    expect(remove).toHaveBeenCalledOnce()
    expect(queue.getSnapshot()).toEqual([])
  })

  it('removes the name of an archive that has only folders', async () => {
    const [item] = await nodeStore.decrypt([await server.addFolder('Secret plans')])
    if (!item) throw new Error('No folder')
    await queue.startZipOf([{ item, file: null, children: [] }], safeId)
    await settled('done')
    queue.forget(safeId)
    await expect.poll(() => queue.getSnapshot()).toEqual([])
  })
})
