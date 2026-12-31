import { beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import type { ReadableItem } from '@/features/files/item'
import { nodeStore } from '@/features/files/nodeStore'
import { setDescription } from '@/features/files/operations'
import { readBlob, remoteFile } from '@/features/files/remoteFile'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import type { Node } from '@/services/api/types'
import { type Bytes, generateVaultKey, KeyStore, toHex } from '@/services/crypto'
import { getVault, setVault } from '@/services/vault/session'
import { openTestVault } from '@/test/utils'
import { retryDefaults } from '@/utils/retry'
import { collectFromInput } from './collect'
import { uploadLimits, UploadQueue, type UploadStatus } from './uploadQueue'

const CHUNK = 65536
const MODIFIED = 1_750_000_000_000

let server: FakeFileServer
let queue: UploadQueue

beforeEach(() => {
  retryDefaults.baseDelay = 1
  uploadLimits.chunkSize = CHUNK
  openTestVault()
  server = new FakeFileServer().install()
  queue = new UploadQueue()
})

const pattern = (size: number, seed = 1): Bytes =>
  Uint8Array.from({ length: size }, (_, index) => (index * 31 + seed * 17 + (index >> 8)) & 0xff)

const text = (value: string): Bytes => new TextEncoder().encode(value)

function makeFile(name: string, data: Bytes, path = '') {
  const file = new File([data], name, { lastModified: MODIFIED })
  Object.defineProperty(file, 'webkitRelativePath', { value: path })
  return file
}

const add = (files: File[], parentId: string | null = null) => queue.add(collectFromInput(files), parentId)
const statuses = () => queue.getSnapshot().map(({ status }) => status)
const settled = (...expected: UploadStatus[]) => expect.poll(statuses, { timeout: 5000 }).toEqual(expected)
const firstId = () => queue.getSnapshot()[0]?.id ?? ''
const recordsOf = (index: number) => server.sentRecords.filter((sent) => sent.index === index).map(({ record }) => toHex(record))
const newName = async () => (await nodeStore.fetchChildren(null)).map(({ label }) => label).sort()

async function load(node: Node | undefined): Promise<{ item: ReadableItem; bytes: Bytes }> {
  const [item] = await nodeStore.decrypt(node ? [node] : [])
  if (!item?.readable) throw new Error('Unreadable')
  const file = remoteFile(item)
  if (!file) throw new Error('No content')
  const blob = await readBlob(file, '', 1e8, { signal: new AbortController().signal })
  return { item, bytes: new Uint8Array(await blob.arrayBuffer()) }
}

const expectContent = async (node: Node | undefined, data: Bytes) => expect(toHex((await load(node)).bytes)).toBe(toHex(data))

/** Holds matching requests back until the returned function is called. */
function hold(path: RegExp) {
  let release: () => void = () => undefined
  const gate = new Promise<void>((resolve) => {
    release = resolve
  })
  server.before = (request) => (path.test(request.path) ? gate : undefined)
  return () => {
    server.before = null
    release()
  }
}

describe('uploading', () => {
  it('stores verifiable content and sealed metadata', async () => {
    const data = pattern(CHUNK * 3 + 5)
    await add([makeFile('report.pdf', data), makeFile('empty.txt', pattern(0))])
    await settled('done', 'done')
    const nodes = await nodeStore.fetchChildren(null)
    const report = nodes.find((item) => item.label === 'report.pdf')?.node
    await expectContent(report, data)
    expect((await load(report)).item.meta).toMatchObject({ mime: 'application/pdf', size: data.length, modified: MODIFIED })
    await expectContent(nodes.find((item) => item.label === 'empty.txt')?.node, pattern(0))
    expect(JSON.stringify(server.requests.map(({ body }) => (body instanceof Uint8Array ? '' : body)))).not.toContain('report')
    expect(localStorage).toHaveLength(0)
  })

  it('keeps the number of chunks in flight bounded', async () => {
    let running = 0
    let peak = 0
    server.before = async ({ method }) => {
      if (method !== 'PUT') return
      peak = Math.max(peak, ++running)
      await new Promise((resolve) => setTimeout(resolve, 2))
      running--
    }
    await add([1, 2, 3, 4].map((seed) => makeFile(`${seed}.bin`, pattern(CHUNK * 4, seed))))
    await settled('done', 'done', 'done', 'done')
    expect(peak).toBeGreaterThan(1)
    expect(peak).toBeLessThanOrEqual(uploadLimits.chunks)
  })

  it('lists the folder once for many files and still sees names taken by the same batch', async () => {
    const files = Array.from({ length: 30 }, (_, index) => makeFile(`${index % 29}.txt`, pattern(3, index)))
    await add(files)
    await settled(...files.map(() => 'done' as const))
    expect(server.count('GET', /^\/nodes\?/)).toBe(1)
    expect(new Set(await newName()).size).toBe(30)
  })

  it('creates the folders of a tree once and merges with existing ones', async () => {
    const existing = await server.addFolder('trip')
    await add([
      makeFile('a.txt', pattern(1), 'Trip/day 1/a.txt'),
      makeFile('b.txt', pattern(2), 'Trip/day 1/b.txt'),
      makeFile('c.txt', pattern(3), 'Trip/c.txt'),
    ])
    await settled('done', 'done', 'done')
    expect(server.children(null)).toHaveLength(1)
    const inside = await nodeStore.fetchChildren(existing.id)
    expect(inside.map(({ label }) => label).sort()).toEqual(['c.txt', 'day 1'])
    expect(server.children(inside.find(({ kind }) => kind === 'folder')?.id ?? '')).toHaveLength(2)
  })
})

describe('retries', () => {
  it('sends identical bytes for the same chunk', async () => {
    server.fail('PUT', /chunks\/1$/, 'network')
    server.fail('PUT', /chunks\/1$/, 'lost-answer')
    server.fail('PUT', /chunks\/1$/, { status: 503, code: 'internal' })
    await add([makeFile('a.bin', pattern(CHUNK * 3))])
    await settled('done')
    expect(recordsOf(1)).toHaveLength(4)
    expect(new Set(recordsOf(1)).size).toBe(1)
    expect([...recordsOf(0), ...recordsOf(2)]).toHaveLength(2)
  })

  it('waits out a long rate limit and resends the same record', async () => {
    server.fail('PUT', /chunks\/0$/, { status: 429, code: 'rate_limited' }, 15)
    await add([makeFile('a.bin', pattern(10))])
    await settled('done')
    expect(recordsOf(0)).toHaveLength(16)
    expect(new Set(recordsOf(0)).size).toBe(1)
  })

  it('gives up after repeated failures and continues on request with a fresh nonce', async () => {
    server.fail('PUT', /chunks\/1$/, 'network', 6)
    const data = pattern(CHUNK * 2)
    await add([makeFile('a.bin', data)])
    await settled('failed')
    queue.retry(firstId())
    await settled('done')
    expect(new Set(recordsOf(1)).size).toBe(2)
    await expectContent(server.children(null)[0], data)
  })

  it('explains a full quota and leaves nothing behind', async () => {
    server.fail('POST', /^\/uploads$/, { status: 413, code: 'quota_exceeded', message: 'not enough storage space left' })
    await add([makeFile('a.bin', pattern(10))])
    await settled('failed')
    expect(queue.getSnapshot()[0]?.error).toContain('storage space')
    const message = 'too many unfinished uploads; finish or cancel some first'
    server.fail('POST', /^\/uploads$/, { status: 413, code: 'quota_exceeded', message })
    queue.retry(firstId())
    await expect.poll(() => queue.getSnapshot()[0]?.error).toContain('unfinished uploads')
    expect(localStorage).toHaveLength(0)
  })

  it.each([
    ['POST', /^\/uploads$/],
    ['PUT', /chunks\/0$/],
    ['POST', /commit$/],
  ] as const)('explains a full server without retrying and frees the space on request (%s %s)', async (method, path) => {
    server.fail(method, path, { status: 507, code: 'server_full' }, 2)
    await add([makeFile('a.bin', pattern(10))])
    await settled('failed')
    expect(server.count(method, path)).toBe(1)
    expect(queue.getSnapshot()[0]?.error).toContain('disk of the server is full')
    queue.retry(firstId())
    await expect.poll(() => server.count(method, path)).toBe(2)
    await settled('failed')
    await queue.cancel(firstId())
    expect(server.uploads.size).toBe(0)
  })

  it('waits for the connection', async () => {
    const onLine = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    server.fail('PUT', /chunks\/0$/, 'network')
    await add([makeFile('a.bin', pattern(10))])
    await expect.poll(() => queue.getSnapshot()[0]?.waiting).toBe(true)
    onLine.mockReturnValue(true)
    window.dispatchEvent(new Event('online'))
    await settled('done')
  })
})

describe('commit', () => {
  it('repeats the same commit when the answer was lost', async () => {
    server.fail('POST', /commit$/, 'lost-answer')
    await add([makeFile('a.bin', pattern(CHUNK + 1))])
    await settled('done')
    const [first, second] = server.requests.filter(({ path }) => path.endsWith('/commit'))
    expect(second).toEqual(first)
    expect(server.children(null)).toHaveLength(1)
  })

  it('finishes a retry whose first commit had succeeded', async () => {
    server.fail('POST', /commit$/, 'lost-answer', 6)
    await add([makeFile('a.bin', pattern(10))])
    await settled('failed')
    queue.retry(firstId())
    await settled('done')
    expect(server.children(null)).toHaveLength(1)
  })

  it('sends a record again when the server lost it', async () => {
    let dropped = false
    server.before = ({ path }) => {
      if (dropped || !path.endsWith('/commit')) return
      dropped = true
      server.chunks.get(path.split('/')[2] ?? '')?.delete(0)
    }
    const data = pattern(CHUNK * 2)
    await add([makeFile('a.bin', data)])
    await settled('done')
    await expectContent(server.children(null)[0], data)
  })

  it('starts over with a new content ID when the server replaced a record', async () => {
    let replaced = false
    server.before = ({ path }) => {
      if (replaced || !path.endsWith('/commit')) return
      replaced = true
      server.chunks.get(path.split('/')[2] ?? '')?.set(0, new Uint8Array(CHUNK + 28))
    }
    const data = pattern(CHUNK * 2)
    await add([makeFile('a.bin', data)])
    await settled('done')
    expect(server.count('POST', /^\/uploads$/)).toBe(2)
    expect(server.chunks.size).toBe(1)
    expect(await newName()).toEqual(['a.bin'])
    await expectContent(server.children(null)[0], data)
  })
})

describe('name conflicts', () => {
  it('replaces the content and keeps identity, name and description', async () => {
    const node = await server.addFile('Report.txt', 'old')
    await setDescription((await load(node)).item, 'kept')
    await add([makeFile('report.txt', pattern(20))])
    await settled('conflict')
    queue.resolveConflict(firstId(), 'replace', false)
    await settled('done')
    const { item, bytes } = await load(server.nodes.get(node.id))
    expect(item.meta).toMatchObject({ name: 'Report.txt', description: 'kept', size: 20 })
    expect(bytes).toHaveLength(20)
    expect(server.children(null)).toHaveLength(1)
  })

  it('keeps both, skips, and applies one answer to the whole batch', async () => {
    await server.addFile('a.txt', 'a')
    await server.addFile('b.txt', 'b')
    await add([makeFile('a.txt', pattern(1)), makeFile('b.txt', pattern(1))])
    await settled('conflict', 'conflict')
    queue.resolveConflict(firstId(), 'keep-both', true)
    await settled('done', 'done')
    expect(await newName()).toEqual(['a (1).txt', 'a.txt', 'b (1).txt', 'b.txt'])
    queue.clearFinished()
    await add([makeFile('a.txt', pattern(1))])
    await settled('conflict')
    queue.resolveConflict(firstId(), 'skip', false)
    await settled('skipped')
  })

  it('merges a change of the metadata made during the upload', async () => {
    const node = await server.addFile('a.txt', 'old')
    const { item } = await load(node)
    await add([makeFile('a.txt', pattern(5))])
    await settled('conflict')
    const release = hold(/commit$/)
    queue.resolveConflict(firstId(), 'replace', false)
    await settled('finishing')
    await setDescription(item, 'meanwhile')
    release()
    await settled('done')
    expect((await load(server.nodes.get(node.id))).item.meta).toMatchObject({ description: 'meanwhile', size: 5 })
  })

  it('does not overwrite content that changed during the upload', async () => {
    const node = await server.addFile('a.txt', 'old')
    await add([makeFile('a.txt', pattern(6))])
    await settled('conflict')
    const release = hold(/commit$/)
    queue.resolveConflict(firstId(), 'replace', false)
    await settled('finishing')
    const { content } = await server.addFile('other.txt', 'other')
    server.update(node.id, { content })
    release()
    await settled('failed')
    expect(queue.getSnapshot()[0]?.error).toContain('changed somewhere else')
    expect(server.nodes.get(node.id)?.content?.id).toBe(content?.id)
  })

  it('asks again after a change elsewhere, although the answer was for all', async () => {
    const node = await server.addFile('a.txt', 'old')
    const other = await server.addFile('other.txt', 'newer from the phone')
    await add([makeFile('a.txt', text('mine'))])
    await settled('conflict')
    server.before = ({ path }) => {
      if (!path.endsWith('/commit')) return
      server.before = null
      server.update(node.id, { content: other.content })
    }
    queue.resolveConflict(firstId(), 'replace', true)
    await settled('failed')
    queue.retry(firstId())
    await settled('conflict')
    expect(server.nodes.get(node.id)?.content?.id).toBe(other.content?.id)
    queue.resolveConflict(firstId(), 'keep-both', false)
    await settled('done')
    expect(await newName()).toEqual(['a (1).txt', 'a.txt', 'other.txt'])
  })

  it.each([1, 3])('never replaces a file of the same batch, with %i files at once', async (files) => {
    const limit = uploadLimits.files
    uploadLimits.files = files
    try {
      const node = await server.addFile('a.txt', 'old')
      await add([makeFile('a.txt', text('first')), makeFile('A.txt', text('second'))])
      await expect.poll(() => statuses().filter((status) => status === 'conflict')).toHaveLength(Math.min(files, 2))
      queue.resolveConflict(firstId(), 'replace', true)
      await settled('done', 'done')
      const kept = server.children(null)
      expect(kept).toHaveLength(2)
      const contents = await Promise.all(kept.map(async (entry) => new TextDecoder().decode((await load(entry)).bytes)))
      expect(contents.sort()).toEqual(['first', 'second'])
      expect(kept.map(({ id }) => id)).toContain(node.id)
    } finally {
      uploadLimits.files = limit
    }
  })
})

describe('the replaced version', () => {
  const trashed = () => Array.from(server.nodes.values()).filter((node) => node.trashed_at !== null)

  async function replace(data: Bytes) {
    await add([makeFile('doc.txt', data)])
    await settled('conflict')
    queue.resolveConflict(firstId(), 'replace', false)
  }

  it('ends up in the trash with its content', async () => {
    const node = await server.addFile('doc.txt', 'old')
    await replace(text('new'))
    await settled('done')
    expect(queue.getSnapshot()[0]?.replaced).toBe(true)
    await expectContent(server.nodes.get(node.id), text('new'))
    expect(trashed()).toHaveLength(1)
    const { item, bytes } = await load(trashed()[0])
    expect(item.label).toMatch(/^doc \(replaced \d{4}-\d\d-\d\d \d\d\.\d\d\.\d\d\)\.txt$/)
    expect(new TextDecoder().decode(bytes)).toBe('old')
    expect(await newName()).toEqual(['doc.txt'])
  })

  it('stays in place when there is no room for the copy', async () => {
    const node = await server.addFile('doc.txt', 'old')
    server.fail('POST', /copy$/, { status: 413, code: 'quota_exceeded' })
    await replace(text('new'))
    await settled('failed')
    await expectContent(server.nodes.get(node.id), text('old'))
    expect(server.nodes.size).toBe(1)
  })

  it('leaves no visible copy when the upload is refused', async () => {
    const node = await server.addFile('doc.txt', 'old')
    server.fail('POST', /commit$/, { status: 413, code: 'quota_exceeded' })
    await replace(text('new'))
    await settled('failed')
    await expect.poll(trashed).toHaveLength(1)
    await expectContent(server.nodes.get(node.id), text('old'))
    expect(await newName()).toEqual(['doc.txt'])
  })

  it.each(['trashed', 'deleted', 'trashed with its folder'])('stays visible when the original was %s in between', async (how) => {
    const node = await server.addFile('doc.txt', 'old')
    const release = hold(/commit$/)
    await replace(text('new'))
    await expect.poll(() => server.count('POST', /commit$/)).toBe(1)
    server.fail('POST', /commit$/, 'network', 10)
    setVault(null)
    release()
    await new Promise((resolve) => setTimeout(resolve, 100))
    if (how === 'trashed') server.update(node.id, { trashed_at: 5 })
    else if (how === 'deleted') server.nodes.delete(node.id)
    else {
      openTestVault()
      const folder = await server.addFolder('Old things')
      server.update(node.id, { parent_id: folder.id })
      server.update(folder.id, { trashed_at: 5 })
    }
    for (let start = 0; start < 2; start++) {
      setVault(null)
      openTestVault()
      queue = new UploadQueue()
      await queue.restore()
      const [copy, ...others] = server.children(null)
      expect(others).toEqual([])
      await expectContent(copy, text('old'))
    }
  })

  it('is cleaned up after an interruption, unless somebody uses the copy', async () => {
    for (const isUsed of [false, true]) {
      const node = await server.addFile('doc.txt', 'old')
      const release = hold(/commit$/)
      await replace(text('new'))
      await expect.poll(() => server.count('POST', /commit$/)).toBeGreaterThan(0)
      const copy = server.children(null).find(({ id }) => id !== node.id)
      if (isUsed) server.update(copy?.id ?? '', {})
      setVault(null)
      release()
      await new Promise((resolve) => setTimeout(resolve, 50))
      openTestVault()
      queue = new UploadQueue()
      await queue.restore()
      expect(server.nodes.get(copy?.id ?? '')?.trashed_at === null).toBe(isUsed)
      server.nodes.clear()
      server.uploads.clear()
      server.requests.length = 0
      setVault(null)
      openTestVault()
      queue = new UploadQueue()
      await queue.restore()
    }
  })
})

describe('an unknown result', () => {
  const lose = (then: Parameters<FakeFileServer['fail']>[2]) => {
    server.fail('POST', /commit$/, 'lost-answer')
    server.fail('POST', /commit$/, then, 5)
  }

  it('stays unknown when only refusals follow', async () => {
    const node = await server.addFile('a.txt', 'old')
    await add([makeFile('a.txt', text('new'))])
    await settled('conflict')
    lose({ status: 429, code: 'rate_limited' })
    queue.resolveConflict(firstId(), 'replace', false)
    await settled('failed')
    expect(queue.getSnapshot()[0]?.error).toContain('may already be stored')
    server.fail('POST', /^\/uploads$/, { status: 413, code: 'quota_exceeded' })
    queue.retry(firstId())
    await expect.poll(() => server.count('POST', /^\/uploads$/)).toBe(2)
    await settled('failed')
    await queue.cancel(firstId())
    await settled('done')
    await expectContent(server.nodes.get(node.id), text('new'))
    expect(await newName()).toEqual(['a.txt'])
  })

  it('asks before replacing what another device stored since', async () => {
    const node = await server.addFile('a.txt', 'old')
    await add([makeFile('a.txt', text('mine'))])
    await settled('conflict')
    lose('network')
    queue.resolveConflict(firstId(), 'replace', true)
    await settled('failed')
    const { content } = await server.addFile('phone.txt', 'phone')
    server.update(node.id, { content })
    queue.retry(firstId())
    await settled('conflict')
    expect(server.nodes.get(node.id)?.content?.id).toBe(content?.id)
  })

  it('is explained and checked before the upload is discarded', async () => {
    server.fail('POST', /commit$/, 'lost-answer', 6)
    await add([makeFile('a.bin', pattern(10))])
    await settled('failed')
    expect(queue.getSnapshot()[0]?.error).toContain('may already be stored')
    server.fail('GET', /^\/nodes\/[0-9a-f]+$/, 'network')
    await queue.cancel(firstId())
    await settled('failed')
    await queue.cancel(firstId())
    await settled('done')
    expect(server.children(null)).toHaveLength(1)
  })
})

describe('the end of a session', () => {
  it('tells the same user once how many files were lost', async () => {
    hold(/chunks/)
    await add(Array.from({ length: 10 }, (_, index) => makeFile(`${index}.bin`, pattern(CHUNK, index))))
    await expect.poll(() => statuses().filter((status) => status === 'uploading')).toHaveLength(3)
    const { userId } = getVault()
    setVault(null)
    expect(queue.takeLost('f'.repeat(32))).toBe(0)
    expect(queue.takeLost(userId)).toBe(7)
    expect(queue.takeLost(userId)).toBe(0)
  })

  it('never creates a folder in the account that signs in next', async () => {
    const release = hold(/nodes\?parent=root/)
    await add([makeFile('x.txt', text('x'), 'Secret project/x.txt')])
    await expect.poll(() => server.count('GET', /nodes/)).toBe(1)
    const next = { ...getVault(), userId: 'c'.repeat(32), vaultKey: generateVaultKey() }
    setVault(null)
    setVault(next)
    release()
    await new Promise((resolve) => setTimeout(resolve, 100))
    expect(server.nodes.size).toBe(0)
  })
})

describe('cancel and resume', () => {
  async function interrupt(file: File) {
    const release = hold(/chunks\/2$/)
    await add([file])
    await expect.poll(() => server.count('PUT', /chunks\/2$/)).toBe(1)
    await expect.poll(() => queue.getSnapshot()[0]?.sent).toBe(file.size - CHUNK)
    // Locking the vault stops the queue just like closing the page.
    setVault(null)
    release()
    openTestVault()
    queue = new UploadQueue()
    await queue.restore()
    await settled('interrupted')
  }

  it('removes the upload here and on the server', async () => {
    const release = hold(/chunks/)
    await add([makeFile('a.bin', pattern(CHUNK * 3))])
    await settled('uploading')
    await queue.cancel(firstId())
    release()
    await expect.poll(statuses).toEqual([])
    expect([server.uploads.size, server.nodes.size]).toEqual([0, 0])
    expect(localStorage).toHaveLength(0)
  })

  it('continues with the same file and sends only missing chunks', async () => {
    const data = pattern(CHUNK * 4)
    await interrupt(makeFile('a.bin', data))
    expect(queue.getSnapshot()[0]).toMatchObject({ name: 'a.bin', size: data.length, modified: MODIFIED })
    expect(JSON.stringify(localStorage)).not.toContain('a.bin')
    const before = server.sentRecords.length
    expect(queue.resume(firstId(), makeFile('a.bin', pattern(CHUNK * 4 + 1)))).toContain('not the same file')
    expect(queue.resume(firstId(), makeFile('a.bin', data))).toBeNull()
    await settled('done')
    expect(server.sentRecords.slice(before).map(({ index }) => index)).toEqual([2])
    await expectContent(server.children(null)[0], data)
  })

  it.each([
    { status: 401, code: 'unauthorized', times: 1 },
    { status: 429, code: 'rate_limited', times: 6 },
  ] as const)('keeps what was sent when registering again fails with $code', async ({ times, ...failure }) => {
    const data = pattern(CHUNK * 4)
    await interrupt(makeFile('a.bin', data))
    const before = server.sentRecords.length
    server.fail('POST', /^\/uploads$/, failure, times)
    expect(queue.resume(firstId(), makeFile('a.bin', data))).toBeNull()
    await settled('failed')
    queue.retry(firstId())
    await settled('done')
    expect(server.sentRecords.slice(before).map(({ index }) => index)).toEqual([2])
    await expectContent(server.children(null)[0], data)
  })

  it('starts over instead of mixing two versions of the same size and time', async () => {
    const changed = pattern(CHUNK * 4, 2)
    await interrupt(makeFile('volume.hc', pattern(CHUNK * 4, 1)))
    expect(queue.resume(firstId(), makeFile('volume.hc', changed))).toBeNull()
    await settled('done')
    expect(server.children(null)).toHaveLength(1)
    await expectContent(server.children(null)[0], changed)
  })

  it('continues when the same file is simply uploaded again', async () => {
    const data = pattern(CHUNK * 4)
    await interrupt(makeFile('a.bin', data))
    const before = server.sentRecords.length
    await add([makeFile('a.bin', data)])
    await settled('done')
    expect(server.sentRecords).toHaveLength(before + 1)
    expect(await newName()).toEqual(['a.bin'])
  })

  it('gets a free name when its own was taken meanwhile', async () => {
    const data = pattern(CHUNK * 4)
    await interrupt(makeFile('a.bin', data))
    await add([makeFile('a.bin', pattern(10))])
    await expect.poll(statuses).toEqual(['interrupted', 'done'])
    expect(queue.resume(firstId(), makeFile('a.bin', data))).toBeNull()
    await expect.poll(statuses).toEqual(['done', 'done'])
    expect((await newName()).toSorted()).toEqual(['a (1).bin', 'a.bin'])
  })

  it('does not trust a chunk the server lists without a local hash', async () => {
    const data = pattern(CHUNK * 4)
    await interrupt(makeFile('a.bin', data))
    const [contentId = ''] = server.uploads.keys()
    server.chunks.get(contentId)?.set(2, new Uint8Array(CHUNK + 28))
    queue.resume(firstId(), makeFile('a.bin', data))
    await settled('done')
    await expectContent(server.children(null)[0], data)
  })

  it('leaves an upload alone that another tab is driving', async () => {
    const release = hold(/chunks\/2$/)
    await add([makeFile('a.bin', pattern(CHUNK * 3))])
    await expect.poll(() => server.count('PUT', /chunks\/2$/)).toBe(1)
    const otherTab = new UploadQueue()
    await otherTab.restore()
    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(otherTab.getSnapshot()).toEqual([])
    release()
    await settled('done')
  })
})

describe('background uploads', () => {
  const register = vi.fn<(tag: string) => Promise<void>>()

  beforeEach(() => {
    register.mockReset().mockResolvedValue()
    vi.stubGlobal('SyncManager', vi.fn())
    const serviceWorker = { controller: {}, ready: Promise.resolve({ sync: { register } }) }
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: serviceWorker })
    onTestFinished(() => {
      Reflect.deleteProperty(window, 'SyncManager')
      Reflect.deleteProperty(navigator, 'serviceWorker')
    })
  })

  const stagedOf = async () => {
    const store = await KeyStore.open()
    const { userId } = getVault()
    const states = await store.listUploads(userId)
    return Promise.all(states.map(({ contentId }) => store.isStaged(userId, contentId)))
  }

  async function leave(files: File[]) {
    const release = hold(/chunks/)
    await add(files)
    await expect.poll(() => queue.getSnapshot().filter(({ background }) => background).length).toBe(files.length)
    setVault(null)
    release()
    openTestVault()
    queue = new UploadQueue()
  }

  it('sends the staged records and removes them afterwards', async () => {
    const data = pattern(CHUNK * 3 + 5)
    server.fail('PUT', /chunks\/1$/, 'network')
    await add([makeFile('a.bin', data)])
    await settled('done')
    expect(new Set(recordsOf(1)).size).toBe(1)
    await expectContent(server.children(null)[0], data)
    expect(await stagedOf()).toEqual([])
  })

  it('stages more files than are sent at once and continues them without asking', async () => {
    await leave([1, 2, 3, 4, 5].map((seed) => makeFile(`${seed}.bin`, pattern(CHUNK, seed))))
    expect(await stagedOf()).toEqual([true, true, true, true, true])
    expect(await queue.restore()).toBe(5)
    expect(register).toHaveBeenCalledWith('uploads')
    expect(queue.getSnapshot()).toEqual([])
  })

  it('offers to resume when the browser does not allow it any more', async () => {
    await leave([makeFile('a.bin', pattern(CHUNK * 2))])
    register.mockRejectedValue(new DOMException('Denied', 'NotAllowedError'))
    expect(await queue.restore()).toBe(0)
    await settled('interrupted')
    expect(await stagedOf()).toEqual([false])
  })

  it('uploads files above the limit from the page', async () => {
    const { bytes } = uploadLimits.background
    uploadLimits.background.bytes = CHUNK
    onTestFinished(() => {
      uploadLimits.background.bytes = bytes
    })
    const release = hold(/chunks/)
    await add([makeFile('a.bin', pattern(CHUNK * 2))])
    await settled('uploading')
    expect(await stagedOf()).toEqual([false])
    release()
    await settled('done')
  })
})
