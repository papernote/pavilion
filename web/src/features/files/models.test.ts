import { describe, expect, it } from 'vitest'
import type { Node } from '@/services/api/types'
import { fileType } from './fileType'
import type { FileItem } from './item'
import { labelledName, nameProblem, toDisplayName, toLocalName, toStoredName, uniqueName } from './names'
import { emptySelection, moveTo, prune, select, selectAll, type Selection, selectOnly, toggle } from './selection'
import { searchItems, sortItems } from './sort'

const order = ['a', 'b', 'c', 'd', 'e']
const ids = (selection: Selection) => Array.from(selection.ids).sort().join('')

describe('selection', () => {
  it('replaces with a click, toggles with Ctrl and extends with Shift', () => {
    let selection = select(emptySelection, order, 'b')
    expect(ids(selection)).toBe('b')
    selection = select(selection, order, 'd', { toggle: true })
    expect(ids(selection)).toBe('bd')
    selection = select(selection, order, 'e', { range: true })
    expect(ids(selection)).toBe('de')
    selection = select(selection, order, 'b', { range: true })
    expect(ids(selection)).toBe('bcd')
    selection = select(selection, order, 'c', { toggle: true })
    expect(ids(selection)).toBe('bd')
  })

  it('adds a range to the selection with Ctrl and Shift', () => {
    const start = toggle(selectOnly('a'), 'c')
    expect(ids(select(start, order, 'd', { toggle: true, range: true }))).toBe('acd')
  })

  it('moves the cursor within bounds, extends it, or moves it without selecting', () => {
    const start = selectOnly('b')
    expect(ids(moveTo(start, order, 99))).toBe('e')
    expect(ids(moveTo(start, order, -1))).toBe('a')
    expect(ids(moveTo(start, order, 3, { range: true }))).toBe('bcd')
    const moved = moveTo(start, order, 3, { toggle: true })
    expect([ids(moved), moved.active]).toEqual(['b', 'd'])
    expect(moveTo(emptySelection, [], 0)).toBe(emptySelection)
  })

  it('selects everything and forgets items that disappeared', () => {
    const all = selectAll(emptySelection, order)
    expect(ids(all)).toBe('abcde')
    expect(ids(prune(all, ['b', 'c']))).toBe('bc')
    expect(prune(all, order)).toBe(all)
  })
})

describe('names', () => {
  it('numbers names that differ only in case or Unicode form', () => {
    const taken = new Set(['r\u00e9sum\u00e9.pdf', 'r\u00e9sum\u00e9 (1).pdf'])
    expect(uniqueName('Re\u0301sume\u0301.pdf', taken)).toBe('Re\u0301sume\u0301 (2).pdf')
    expect(uniqueName('free.txt', taken)).toBe('free.txt')
    const long = 'x'.repeat(255)
    expect(uniqueName(long, new Set([long]))).toHaveLength(255)
  })

  it('refuses names other clients cannot store', () => {
    for (const name of ['', ' ', '.', '..', 'a/b', 'a\\b', 'a\u0000b', 'x'.repeat(256)]) {
      expect(nameProblem(name)).not.toBeNull()
    }
    expect(nameProblem('x'.repeat(255))).toBeNull()
    expect(toStoredName('a\\b')).toBe('a_b')
    expect(toStoredName(`${'x'.repeat(300)}.txt`)).toHaveLength(255)
  })

  it('removes characters from local names that disguise the extension', () => {
    expect(toLocalName('invoice\u202Efdp.exe')).toBe('invoicefdp.exe')
    expect(toLocalName('a\u200B\u2066b\uFEFF.txt')).toBe('ab.txt')
    expect(toLocalName('\u{1F469}\u200D\u{1F4BB}.png')).toBe('\u{1F469}\u200D\u{1F4BB}.png')
  })

  it('labels a name before the extension and keeps it short enough', () => {
    expect(labelledName('doc.txt', 'old')).toBe('doc (old).txt')
    const long = labelledName(`${'x'.repeat(251)}.txt`, 'old')
    expect([long.length, long.slice(-10)]).toEqual([255, ' (old).txt'])
  })

  it('disarms untrusted names', () => {
    expect(toDisplayName('invoice\u202Efdp.exe')).toBe('invoice\uFFFDfdp.exe')
    expect(toLocalName('../../etc/passwd')).toBe('.._.._etc_passwd')
    expect(toLocalName('..')).not.toMatch(/^\.+$/)
    expect(toLocalName('CON.txt')).toBe('_CON.txt')
  })
})

function item(id: string, name: string, values: { kind?: Node['kind']; size?: number; modified?: number } = {}): FileItem {
  const { kind = 'file', size = 0, modified = 0 } = values
  const node = { id, kind, updated_at: modified, trashed_at: null } as Node
  return { id, kind, node, parentId: null, label: name, size, modified, readable: true, meta: { name }, key: new Uint8Array(32) as never }
}

describe('sorting', () => {
  const items = [
    item('1', 'File 10.txt', { size: 5, modified: 3 }),
    item('2', 'file 2.txt', { size: 9, modified: 1 }),
    item('3', 'zebra', { kind: 'folder' }),
    item('4', 'Alpha.png', { size: 5, modified: 2 }),
  ]
  const sorted = (key: 'name' | 'size' | 'modified' | 'type' | 'activity', direction: 'asc' | 'desc') =>
    sortItems(items, { key, direction })
      .map(({ id }) => id)
      .join('')

  it('orders numbers naturally and keeps folders first in both directions', () => {
    expect(sorted('name', 'asc')).toBe('3421')
    expect(sorted('name', 'desc')).toBe('3124')
  })

  it('breaks ties by name', () => {
    expect(sorted('size', 'asc')).toBe('3412')
    expect(sorted('modified', 'desc')).toBe('3142')
    expect(sorted('type', 'asc')).toBe('3421')
  })

  it('orders by the name of the type', () => {
    const mixed = [item('1', 'b.txt'), item('2', 'a.zip'), item('3', 'a.png'), item('4', 'a.txt'), item('5', 'a.odd')]
    const labels = sortItems(mixed, { key: 'type', direction: 'asc' }).map((entry) => fileType(entry).label)
    expect(labels).toEqual(labels.toSorted((a, b) => a.localeCompare(b)))
    const ids = (direction: 'asc' | 'desc') => sortItems(mixed, { key: 'type', direction }).map(({ id }) => id)
    expect(ids('asc').indexOf('4')).toBe(ids('asc').indexOf('1') - 1)
    expect(ids('desc')[0]).toBe(ids('asc').at(ids('asc').at(-1) === '1' ? -2 : -1))
  })

  it('mixes folders into activity', () => {
    expect(sorted('activity', 'desc')).toBe('1423')
  })

  it('finds names by words in any order', () => {
    expect(searchItems(items, 'TXT file').map(({ id }) => id)).toEqual(['1', '2'])
    expect(searchItems(items, 'nothing')).toEqual([])
  })
})
