import { beforeEach, describe, expect, it } from 'vitest'
import type { Node } from '@/services/api/types'
import { toHex } from '@/services/crypto'
import { setVault } from '@/services/vault/session'
import { openTestVault } from '@/test/utils'
import { retryDefaults } from '@/utils/retry'
import type { FileItem, ReadableItem } from './item'
import { nodeStore } from './nodeStore'
import {
  copyAll,
  createFolder,
  deleteAll,
  emptyTrash,
  moveAll,
  rename,
  restoreAll,
  setDescription,
  setStarred,
  trashAll,
} from './operations'
import { readBlob, remoteFile } from './remoteFile'
import { FakeFileServer } from './testing/fakeFileServer'

let server: FakeFileServer

beforeEach(() => {
  retryDefaults.baseDelay = 1
  openTestVault()
  server = new FakeFileServer().install()
})

async function read(node: Node | undefined): Promise<ReadableItem> {
  const [item] = await nodeStore.decrypt(node ? [node] : [])
  if (!item?.readable) throw new Error('Unreadable')
  return item
}

const names = async (parentId: string | null) => (await nodeStore.fetchChildren(parentId)).map((item) => item.label).sort()
const nameOf = (item: FileItem | undefined) => item?.label

async function contentOf(item: ReadableItem) {
  const file = remoteFile(item)
  if (!file) throw new Error('No content')
  return (await readBlob(file, 'text/plain', 1e6, { signal: new AbortController().signal })).text()
}

describe('folders and names', () => {
  it('creates a folder once although the answer was lost', async () => {
    server.fail('POST', /^\/nodes$/, 'lost-answer')
    await createFolder(null, 'Photos')
    expect(await names(null)).toEqual(['Photos'])
    const bodies = server.requests.filter(({ method }) => method === 'POST').map(({ body }) => JSON.stringify(body))
    expect(bodies).toHaveLength(2)
    expect(bodies[0]).toBe(bodies[1])
  })

  it('refuses names that exist, ignoring case', async () => {
    await server.addFolder('Photos')
    await expect(createFolder(null, 'photos')).rejects.toThrow('already exists')
    const file = await read(await server.addFile('a.txt', 'a'))
    await expect(rename(file, 'PHOTOS')).rejects.toThrow('already exists')
    expect(nameOf(await rename(file, 'A.txt'))).toBe('A.txt')
  })

  it('never sends a name in plain text', async () => {
    await createFolder(null, 'Secret plans')
    expect(JSON.stringify(server.requests)).not.toContain('Secret')
  })
})

describe('revision conflicts', () => {
  it('renames on top of an unrelated change and keeps unknown fields', async () => {
    const stale = await read(await server.addFile('a.txt', 'a', null, { unknownFields: new Map([['tag', '"x"']]) }))
    await setDescription(stale, 'from another device')
    const renamed = await rename(stale, 'b.txt')
    expect(renamed.readable && renamed.meta).toMatchObject({ name: 'b.txt', description: 'from another device' })
    expect(renamed.readable && renamed.meta.unknownFields?.get('tag')).toBe('"x"')
  })

  it('does not overwrite a rename or a description from another device', async () => {
    const stale = await read(await server.addFile('a.txt', 'a'))
    await setDescription(await read((await rename(stale, 'theirs.txt')).node), 'theirs')
    await expect(rename(stale, 'mine.txt')).rejects.toThrow('renamed to "theirs.txt"')
    await expect(setDescription(stale, 'mine')).rejects.toThrow('changed somewhere else')
  })

  it('stars although the item changed', async () => {
    const node = await server.addFile('a.txt', 'a')
    const stale = await read(node)
    server.update(node.id, {})
    expect((await setStarred(stale, true)).node.starred).toBe(true)
  })
})

describe('moving and copying', () => {
  it('numbers names that are taken in the target', async () => {
    const folder = await server.addFolder('Target')
    await server.addFile('a.txt', 'old', folder.id)
    const result = await moveAll([await read(await server.addFile('a.txt', 'new'))], folder.id)
    expect([result.done.length, result.renamed]).toEqual([1, 1])
    expect(await names(folder.id)).toEqual(['a (1).txt', 'a.txt'])
  })

  it('reports a move into a subfolder as failed', async () => {
    const outer = await server.addFolder('Outer')
    const inner = await server.addFolder('Inner', outer.id)
    const result = await moveAll([await read(outer)], inner.id)
    expect(result.failed).toHaveLength(1)
    expect(server.nodes.get(outer.id)?.parent_id).toBeNull()
  })

  it('copies folders with new keys, also into themselves', async () => {
    const folder = await server.addFolder('Album')
    const file = await server.addFile('a.txt', 'hello', folder.id)
    await server.addFolder('Empty', folder.id)
    const result = await copyAll([await read(folder)], folder.id)
    expect(result).toMatchObject({ failed: [], skipped: 0 })
    const copy = (await nodeStore.fetchChildren(folder.id)).find((item) => item.label === 'Album')
    expect(await names(copy?.id ?? '')).toEqual(['Empty', 'a.txt'])
    const copied = server.children(copy?.id ?? '').find((node) => node.kind === 'file')
    expect(copied?.content?.id).toBe(file.content?.id)
    expect(copied?.content?.key_envelope).not.toBe(file.content?.key_envelope)
    const [original, duplicate] = [await read(file), await read(copied)]
    expect(toHex(duplicate.key)).not.toBe(toHex(original.key))
    expect(await contentOf(duplicate)).toBe('hello')
  })

  it('counts items inside a folder that could not be copied', async () => {
    const folder = await server.addFolder('Album')
    const file = await server.addFile('a.txt', 'a', folder.id)
    server.update(file.id, { meta_envelope: 'AAAA' })
    expect(await copyAll([await read(folder)], null)).toMatchObject({ skipped: 1, failed: [] })
  })

  it('counts everything below a folder that could not be copied', async () => {
    const folder = await server.addFolder('Album')
    const inner = await server.addFolder('Inner', folder.id)
    await server.addFile('a.txt', 'a', inner.id)
    await server.addFile('b.txt', 'b', inner.id)
    server.update(inner.id, { meta_envelope: 'AAAA' })
    expect(await copyAll([await read(folder)], null)).toMatchObject({ skipped: 3, failed: [] })
  })

  it('keeps a name that another device gave the item meanwhile', async () => {
    const folder = await server.addFolder('Target')
    const stale = await read(await server.addFile('old.txt', 'x'))
    await rename(stale, 'new.txt')
    await moveAll([stale], folder.id)
    expect(await names(folder.id)).toEqual(['new.txt'])
  })

  it('sends no metadata when the name is free', async () => {
    const folder = await server.addFolder('Target')
    await moveAll([await read(await server.addFile('a.txt', 'x'))], folder.id)
    const body = server.requests.find(({ method }) => method === 'PATCH')?.body
    expect(body).not.toHaveProperty('meta_envelope')
  })
})

describe('trash', () => {
  it('keeps the structure when a folder and an item far inside it are selected', async () => {
    const outer = await server.addFolder('Outer')
    const inner = await server.addFolder('Inner', outer.id)
    const file = await server.addFile('a.txt', 'a', inner.id)
    const { done } = await trashAll(await nodeStore.decrypt([file, outer]))
    expect(done.map(nameOf)).toEqual(['Outer'])
    await restoreAll(done)
    expect(server.nodes.get(file.id)).toMatchObject({ parent_id: inner.id, trashed_at: null })
  })

  it('empties only what was shown', async () => {
    const [shown, later] = [await server.addFile('a.txt', 'a'), await server.addFile('b.txt', 'b')]
    server.update(shown.id, { trashed_at: 1000 })
    server.update(later.id, { trashed_at: 2000 })
    await emptyTrash(1000)
    expect([...server.nodes.keys()]).toEqual([later.id])
  })

  it('restores next to an item that took the name', async () => {
    const file = await read(await server.addFile('a.txt', 'a'))
    await trashAll([file])
    await server.addFile('a.txt', 'other')
    const result = await restoreAll([file])
    expect(result.renamed).toBe(1)
    expect(await names(null)).toEqual(['a (1).txt', 'a.txt'])
  })

  it('treats an item that is already gone as deleted and reports other failures', async () => {
    const gone = await read(await server.addFile('gone.txt', 'a'))
    const live = await read(await server.addFile('live.txt', 'a'))
    server.nodes.delete(gone.id)
    const result = await deleteAll([gone, live])
    expect(result.done.map(nameOf)).toEqual(['gone.txt'])
    expect(result.failed.map(({ item }) => item.label)).toEqual(['live.txt'])
  })
})

describe('node store', () => {
  it('keeps a folder usable when one item cannot be decrypted', async () => {
    await server.addFile('good.txt', 'a')
    const broken = await server.addFile('broken.txt', 'a')
    const newer = await server.addFile('newer.txt', 'a')
    server.update(broken.id, { key_envelope: broken.key_envelope.replace(/.{8}$/, 'AAAAAAAA') })
    server.update(newer.id, { meta_envelope: `Ag${newer.meta_envelope.slice(2)}` })
    const items = await nodeStore.fetchChildren(null)
    const seen = items.map((item) => (item.readable ? item.label : item.problem)).sort()
    expect(seen).toEqual(['damaged', 'good.txt', 'unsupported'])
  })

  it('applies changes that arrive while a list is loading', async () => {
    const node = await server.addFile('before.txt', 'a')
    const item = await read(node)
    const query = { type: 'folder', parentId: null } as const
    let release: () => void = () => undefined
    server.before = ({ path }) => {
      if (!path.startsWith('/nodes?')) return
      return new Promise((resolve) => {
        release = resolve
      })
    }
    const stop = nodeStore.subscribe(query, () => undefined)
    await expect.poll(() => server.count('GET', /parent=root/)).toBe(1)
    const changed = await setDescription(item, 'new')
    // The list was read before the change.
    server.nodes.set(node.id, node)
    release()
    await expect.poll(() => nodeStore.getState(query).status).toBe('ready')
    expect(nodeStore.getState(query).items[0]?.node.revision).toBe(changed.node.revision)
    stop()
  })

  it('waits while the server is busy with other lists', async () => {
    await server.addFile('a.txt', 'a')
    server.fail('GET', /^\/nodes\?/, { status: 429, code: 'rate_limited' }, 5)
    const query = { type: 'folder', parentId: null } as const
    const seen = new Set<string>()
    const stop = nodeStore.subscribe(query, () => seen.add(nodeStore.getState(query).status))
    await expect.poll(() => nodeStore.getState(query).items).toHaveLength(1)
    expect(seen).not.toContain('error')
    stop()
  })

  it('treats a list that ends early as an error and keeps what it had', async () => {
    const query = { type: 'folder', parentId: null } as const
    await server.addFile('a.txt', 'a')
    await server.addFile('b.txt', 'b')
    const stop = nodeStore.subscribe(query, () => undefined)
    await expect.poll(() => nodeStore.getState(query).items.length).toBe(2)
    server.fail('GET', /parent=root/, 'cut-off', 2)
    nodeStore.reload(query)
    await expect.poll(() => server.count('GET', /parent=root/)).toBe(2)
    await expect(nodeStore.fetchChildren(null)).rejects.toThrow('Unexpected answer')
    expect(nodeStore.getState(query)).toMatchObject({ status: 'ready', items: [{}, {}] })
    stop()
  })

  it('forgets everything when the vault is locked', async () => {
    await server.addFile('a.txt', 'a')
    const query = { type: 'folder', parentId: null } as const
    const stop = nodeStore.subscribe(query, () => undefined)
    await expect.poll(() => nodeStore.getState(query).items.length).toBe(1)
    setVault(null)
    expect(nodeStore.getState(query).items).toEqual([])
    stop()
  })
})
