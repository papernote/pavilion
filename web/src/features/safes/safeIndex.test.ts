import { describe, expect, it } from 'vitest'
import { UserError } from '@/features/files/errors'
import { FormatError, generateContentKey, newId } from '@/services/crypto'
import {
  addEntries,
  childrenOf,
  createFolder,
  decodeIndex,
  encodeIndex,
  folderSizes,
  moveEntries,
  pathTo,
  removeEntries,
  renameEntry,
  type SafeEntry,
  type SafeTree,
  withoutInner,
} from './safeIndex'

const entry = (name: string, parentId: string | null = null, size?: number): SafeEntry => ({
  id: newId(),
  parentId,
  name,
  modified: 5,
  added: 6,
  file: size === undefined ? null : { size, mime: 'text/plain', key: generateContentKey(), root: new Uint8Array(32).fill(7) },
})

const outer = entry('Outer')
const inner = entry('Inner', outer.id)
const deep = entry('deep.txt', inner.id, 10)
const top = entry('top.txt', null, 3)
const { tree } = addEntries([outer, inner, deep, top])(new Map())
const names = (of: SafeTree, parentId: string | null = null) => childrenOf(of, parentId).map(({ name }) => name).sort()

describe('stored form', () => {
  it('keeps everything', () => {
    const described = new Map(tree).set(top.id, { ...top, description: 'Notes' })
    const stored = JSON.parse(JSON.stringify(encodeIndex(described))) as Record<string, unknown>
    expect(decodeIndex(stored)).toEqual(described)
  })

  it.each([
    ['no list', {}],
    ['a folder that does not exist', { entries: [{ i: 'AAAAAAAAAAAAAAAAAAAAAA', p: 4, n: 'a', m: 1, a: 1 }] }],
    ['an empty name', { entries: [{ i: 'AAAAAAAAAAAAAAAAAAAAAA', n: '', m: 1, a: 1 }] }],
    ['a file without a hash', { entries: [{ i: 'AAAAAAAAAAAAAAAAAAAAAA', n: 'a', m: 1, a: 1, s: 1, k: 'AA' }] }],
  ])('is refused with %s', (_, stored) => {
    expect(() => decodeIndex(stored)).toThrow(FormatError)
  })
})

describe('changes', () => {
  it('numbers names that are taken and does nothing the second time', () => {
    const copy = entry('TOP.txt', null, 1)
    const change = addEntries([copy])(tree)
    expect(names(change.tree)).toEqual(['Outer', 'TOP (1).txt', 'top.txt'])
    expect(change.add).toEqual([copy.file])
    expect(addEntries([copy])(change.tree)).toEqual({ tree: change.tree })
  })

  it('refuses a folder that is gone', () => {
    expect(() => addEntries([entry('a', newId(), 1)])(tree)).toThrow(UserError)
    expect(() => createFolder(newId(), top.id, 'a')(tree)).toThrow(UserError)
  })

  it('refuses names that are taken when the user chose them', () => {
    expect(() => createFolder(newId(), null, 'outer')(tree)).toThrow(UserError)
    expect(() => renameEntry(top.id, 'Outer')(tree)).toThrow(UserError)
    expect(names(renameEntry(top.id, 'TOP.TXT')(tree).tree)).toEqual(['Outer', 'TOP.TXT'])
  })

  it('moves, but never a folder into itself', () => {
    expect(() => moveEntries([outer.id], inner.id)(tree)).toThrow(UserError)
    const moved = moveEntries([deep.id], null)(tree).tree
    expect(names(moved)).toEqual(['Outer', 'deep.txt', 'top.txt'])
    expect(moveEntries([deep.id], null)(moved).tree).toBe(moved)
  })

  it('removes a folder with the files in it', () => {
    const change = removeEntries([outer.id])(tree)
    expect(names(change.tree)).toEqual(['top.txt'])
    expect(change.tree.size).toBe(1)
    expect(change.remove).toEqual([deep.file])
    expect(tree.size).toBe(4)
  })
})

it('reads paths, sizes and selections across folders', () => {
  expect(pathTo(tree, inner.id)).toEqual([outer, inner])
  expect(pathTo(tree, deep.id)).toEqual([])
  expect(folderSizes(tree)).toEqual(new Map([[outer.id, 10], [inner.id, 10]]))
  expect(withoutInner(tree, [outer.id, deep.id, top.id])).toEqual([outer.id, top.id])
})
