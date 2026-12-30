import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nodeStore } from '@/features/files/nodeStore'
import { readBlob, remoteFile } from '@/features/files/remoteFile'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import { collectFromInput } from '@/features/uploads/collect'
import { ApiError } from '@/services/api/client'
import type { Node } from '@/services/api/types'
import { type Bytes, CryptoError, SAFE_BLOCK_SIZE, toHex } from '@/services/crypto'
import { openTestVault } from '@/test/utils'
import { retryDefaults } from '@/utils/retry'
import { moveToSafe } from './moveToSafe'
import { toItem } from './safeFiles'
import { pathTo, removeEntries } from './safeIndex'
import { safeSessions } from './safeSession'
import { safeUploads } from './safeUploads'
import { SAFE_PASSWORD } from './testing/openSafe'

vi.mock('@/services/auth/credentials', async (load) => (await import('./testing/openSafe')).mockCredentials(load))

let server: FakeFileServer
let id: string

beforeEach(async () => {
  retryDefaults.baseDelay = 1
  openTestVault()
  server = new FakeFileServer().install()
  id = await safeSessions.create('Private', SAFE_PASSWORD)
})

const pattern = (size: number): Bytes => Uint8Array.from({ length: size }, (_, index) => (index * 31 + (index >> 8)) & 0xff)
const entries = () => Array.from(safeSessions.get(id)?.tree.values() ?? [])
const paths = () => entries().map(({ parentId, name }) => [...pathTo(safeSessions.get(id)?.tree ?? new Map(), parentId).map((folder) => folder.name), name].join('/')).sort()
const statuses = () => safeUploads.getSnapshot().map(({ status }) => status)
const settled = (...expected: string[]) => expect.poll(statuses, { timeout: 10_000 }).toEqual(expected)
const blocks = () => server.safes.get(id)?.blocks.size

function makeFile(name: string, data: Bytes, path = '') {
  const file = new File([data], name, { lastModified: 1_750_000_000_000 })
  Object.defineProperty(file, 'webkitRelativePath', { value: path })
  return file
}

const upload = (...files: File[]) => safeUploads.addLocal(id, collectFromInput(files), null)

async function read(name: string): Promise<Bytes> {
  const entry = entries().find((other) => other.name === name)
  const item = entry && toItem(id, entry)
  const file = item?.readable ? remoteFile(item) : null
  if (!file) throw new Error(`No file ${name}`)
  const blob = await readBlob(file, '', 1e8, { signal: new AbortController().signal })
  return new Uint8Array(await blob.arrayBuffer())
}

const expectContent = async (name: string, data: Bytes) => expect(toHex(await read(name))).toBe(toHex(data))

async function move(nodes: Node[], onSettled: (kept: number) => void = () => undefined) {
  await moveToSafe(await nodeStore.decrypt(nodes), id, null, onSettled)
}

describe('uploads', () => {
  it.each([0, 1, SAFE_BLOCK_SIZE, SAFE_BLOCK_SIZE + 5])('stores and reads %i bytes in full blocks', async (size) => {
    const data = pattern(size)
    await upload(makeFile('data.bin', data))
    await settled('done')
    expect(blocks()).toBe(Math.max(1, Math.ceil(size / SAFE_BLOCK_SIZE)))
    await expectContent('data.bin', data)
    safeSessions.lock(id)
    await safeSessions.unlock(id, SAFE_PASSWORD)
    await expectContent('data.bin', data)
  })

  it('creates each folder once and numbers equal names', async () => {
    await upload(makeFile('a.txt', pattern(3), 'Trip/a.txt'), makeFile('b.txt', pattern(4), 'Trip/Day/b.txt'), makeFile('c.txt', pattern(5), 'Trip/Day/c.txt'))
    await settled('done', 'done', 'done')
    expect(paths()).toEqual(['Trip', 'Trip/Day', 'Trip/Day/b.txt', 'Trip/Day/c.txt', 'Trip/a.txt'])
    await upload(makeFile('a.txt', pattern(6), 'Trip/a.txt'))
    await settled('done', 'done', 'done', 'done')
    expect(paths()).toContain('Trip/a (1).txt')
  })

  it('refuses a file above the limit without sending any of it', async () => {
    server.maxFileBytes = 10
    await safeSessions.reload()
    await upload(makeFile('big.bin', pattern(11)))
    await settled('failed')
    expect(server.count('PUT', /\/blocks\//)).toBe(0)
  })

  it('leaves nothing behind after a failure and can be repeated', async () => {
    server.fail('PUT', /\/index$/, { status: 413, code: 'quota_exceeded' })
    await upload(makeFile('a.txt', pattern(3)))
    await settled('failed')
    await expect.poll(blocks).toBe(0)
    expect(entries()).toEqual([])
    safeUploads.retry(safeUploads.getSnapshot()[0]?.id ?? '')
    await settled('done')
    await expectContent('a.txt', pattern(3))
  })

  it('reports failed files that leave the list when the vault is locked', async () => {
    const onLoss = vi.fn()
    const stop = safeUploads.onLoss(onLoss)
    server.fail('PUT', /\/index$/, { status: 413, code: 'quota_exceeded' })
    await upload(makeFile('a.txt', pattern(3)))
    await settled('failed')
    await upload(makeFile('b.txt', pattern(3)))
    await settled('failed', 'done')
    safeSessions.lock(id)
    expect(onLoss).toHaveBeenCalledExactlyOnceWith(1)
    await settled()
    stop()
  })

  it('finishes after the vault was locked, and then drops the key', async () => {
    let release: () => void = () => undefined
    const gate = new Promise<void>((resolve) => (release = resolve))
    server.before = ({ path }) => (path.includes('/blocks/') ? gate : undefined)
    await upload(makeFile('a.txt', pattern(3)))
    await expect.poll(() => server.count('PUT', /\/blocks\//)).toBe(1)
    safeSessions.lock(id)
    expect(safeSessions.isClosing(id)).toBe(true)
    release()
    await expect.poll(() => safeSessions.isClosing(id)).toBe(false)
    server.before = null
    await safeSessions.unlock(id, SAFE_PASSWORD)
    await expectContent('a.txt', pattern(3))
  })
})

it('notices a damaged and a missing block', async () => {
  await upload(makeFile('a.txt', pattern(3)))
  await settled('done')
  const stored = server.safes.get(id)?.blocks ?? new Map<string, Bytes>()
  const [[blockId, record] = ['', new Uint8Array()]] = Array.from(stored)
  stored.set(blockId, record.map((byte, index) => (index === 40 ? byte ^ 1 : byte)))
  await expect(read('a.txt')).rejects.toThrow(CryptoError)
  stored.delete(blockId)
  await expect(read('a.txt')).rejects.toThrow(ApiError)
})

it('removes the blocks of a deleted file', async () => {
  await upload(makeFile('a.txt', pattern(3)))
  await settled('done')
  await safeSessions.change(id, removeEntries(entries().map((entry) => entry.id)))
  expect(blocks()).toBe(0)
})

describe('moving into a vault', () => {
  it('copies a folder with everything in it and deletes the original without the trash', async () => {
    const folder = await server.addFolder('Trip')
    const inner = await server.addFolder('Day', folder.id)
    const data = pattern(SAFE_BLOCK_SIZE + 70_000)
    await server.addFile('a.bin', data, inner.id)
    await server.addFile('b.txt', '', folder.id, { description: 'Kept too' })
    const onSettled = vi.fn()
    await move([folder], onSettled)
    await vi.waitFor(() => expect(onSettled).toHaveBeenCalledExactlyOnceWith(0), 10_000)
    expect(server.nodes.size).toBe(0)
    expect(server.count('POST', /\/trash$/)).toBe(0)
    expect(paths()).toEqual(['Trip', 'Trip/Day', 'Trip/Day/a.bin', 'Trip/b.txt'])
    await expectContent('a.bin', data)
    await expectContent('b.txt', new Uint8Array(0))
    expect(entries().find(({ name }) => name === 'b.txt')?.description).toBe('Kept too')
  })

  it('keeps every original until the vault has saved it', async () => {
    const folder = await server.addFolder('Trip')
    const file = await server.addFile('a.txt', 'a', folder.id)
    server.before = ({ method, path }) => {
      if (method === 'PUT' && path.includes('/blocks/')) server.fail('PUT', /\/index$/, { status: 413, code: 'quota_exceeded' })
    }
    const onSettled = vi.fn()
    await move([folder], onSettled)
    await vi.waitFor(() => expect(onSettled).toHaveBeenLastCalledWith(2), 10_000)
    expect(server.nodes.has(file.id)).toBe(true)

    server.before = null
    safeUploads.retry(safeUploads.getSnapshot()[0]?.id ?? '')
    await vi.waitFor(() => expect(onSettled).toHaveBeenLastCalledWith(0), 10_000)
    expect(server.nodes.size).toBe(0)
    await expectContent('a.txt', new TextEncoder().encode('a'))
  })

  it('leaves a file that changed meanwhile, with the folder around it', async () => {
    const folder = await server.addFolder('Trip')
    const changed = await server.addFile('a.txt', 'a', folder.id)
    const other = await server.addFile('b.txt', 'b', folder.id)
    server.before = ({ method, path }) => {
      if (method !== 'PUT' || !path.includes('/blocks/')) return
      server.before = null
      server.update(changed.id, { starred: true })
    }
    const onSettled = vi.fn()
    await move([folder], onSettled)
    await vi.waitFor(() => expect(onSettled).toHaveBeenCalledExactlyOnceWith(2), 10_000)
    expect(Array.from(server.nodes.keys()).sort()).toEqual([folder.id, changed.id].sort())
    expect(server.nodes.has(other.id)).toBe(false)
  })

  it('leaves trashed and unreadable items with their folders', async () => {
    const folder = await server.addFolder('Trip')
    const trashed = await server.addFile('trashed.txt', 'a', folder.id)
    server.update(trashed.id, { trashed_at: 1 })
    const broken = await server.addFile('broken.txt', 'b', folder.id)
    server.update(broken.id, { meta_envelope: trashed.meta_envelope })
    await server.addFile('fine.txt', 'c', folder.id)
    const onSettled = vi.fn()
    await move([folder], onSettled)
    await vi.waitFor(() => expect(onSettled).toHaveBeenCalledExactlyOnceWith(2), 10_000)
    expect(Array.from(server.nodes.keys()).sort()).toEqual([folder.id, trashed.id, broken.id].sort())
    expect(paths()).toEqual(['Trip', 'Trip/fine.txt'])
  })

  it('counts correctly when the answer to the deletion is lost', async () => {
    const file = await server.addFile('a.txt', 'a')
    server.fail('POST', /\/nodes\/delete-exact$/, 'lost-answer')
    const onSettled = vi.fn()
    await move([file], onSettled)
    await vi.waitFor(() => expect(onSettled).toHaveBeenCalledExactlyOnceWith(0), 10_000)
    expect(server.nodes.size).toBe(0)
  })
})
