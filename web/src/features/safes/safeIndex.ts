import { UserError } from '@/features/files/errors'
import { nameKey, uniqueName } from '@/features/files/names'
import { t } from '@/i18n'
import {
  assertKeyLength,
  FormatError,
  fromBase64Url,
  fromHex,
  isValidName,
  toBase64Url,
  toHex,
  type Bytes,
  type ContentKey,
} from '@/services/crypto'

export interface SafeFile {
  size: number
  mime?: string
  key: ContentKey
  /** Hash over all blocks, so that a missing or exchanged block is noticed. */
  root: Bytes
}

export interface SafeEntry {
  /** Also the content ID of a file, whose content never changes. */
  id: string
  parentId: string | null
  name: string
  modified: number
  added: number
  description?: string
  /** Null for a folder. */
  file: SafeFile | null
}

/** Everything in a safe by ID; changes always produce a new tree. */
export type SafeTree = ReadonlyMap<string, SafeEntry>

export interface SafeChange {
  tree: SafeTree
  add?: readonly SafeFile[]
  remove?: readonly SafeFile[]
}

/** Called again for a newer tree when another device was faster, so repeating it must not change more. */
export type SafeBuild = (tree: SafeTree) => SafeChange

// Short names, because the size of the index limits how many files fit.
interface StoredEntry {
  i: string
  /** Position of the parent folder in the list. */
  p?: number
  n: string
  m: number
  a: number
  d?: string
  s?: number
  t?: string
  k?: string
  r?: string
}

export function encodeIndex(tree: SafeTree): { entries: StoredEntry[] } {
  const positions = new Map(Array.from(tree.keys(), (id, position) => [id, position]))
  const entries = Array.from(tree.values(), ({ id, parentId, name, modified, added, description, file }) => {
    const parent = parentId === null ? undefined : positions.get(parentId)
    return {
      i: toBase64Url(fromHex(id)),
      ...(parent !== undefined && { p: parent }),
      n: name,
      m: modified,
      a: added,
      ...(description && { d: description }),
      ...(file && { s: file.size, ...(file.mime !== undefined && { t: file.mime }), k: toBase64Url(file.key), r: toBase64Url(file.root) }),
    }
  })
  return { entries }
}

const isCount = (value: unknown): value is number => Number.isSafeInteger(value) && (value as number) >= 0

function decodeFile({ s, t: mime, k, r }: StoredEntry): SafeFile | null {
  if (k === undefined) return null
  if (!isCount(s) || typeof k !== 'string' || typeof r !== 'string') throw new FormatError('Invalid file in the index')
  const root = fromBase64Url(r)
  if (root.length !== 32) throw new FormatError('Invalid file in the index')
  return { size: s, ...(typeof mime === 'string' && { mime }), key: assertKeyLength(fromBase64Url(k)), root }
}

export function decodeIndex({ entries }: Record<string, unknown>): SafeTree {
  if (!Array.isArray(entries)) throw new FormatError('Invalid index')
  const stored = entries as StoredEntry[]
  const ids = stored.map(({ i }) => toHex(fromBase64Url(i)))
  const tree = new Map<string, SafeEntry>()
  stored.forEach((entry, position) => {
    const id = ids[position] ?? ''
    if (id.length !== 32 || typeof entry.n !== 'string' || !isValidName(entry.n) || !Number.isSafeInteger(entry.m) || !Number.isSafeInteger(entry.a)) {
      throw new FormatError('Invalid entry in the index')
    }
    const parentId = entry.p === undefined ? null : ids[entry.p]
    if (parentId === undefined) throw new FormatError('Invalid folder in the index')
    const description = typeof entry.d === 'string' ? { description: entry.d } : {}
    tree.set(id, { id, parentId, name: entry.n, modified: entry.m, added: entry.a, ...description, file: decodeFile(entry) })
  })
  return tree
}

export const childrenOf = (tree: SafeTree, parentId: string | null) =>
  Array.from(tree.values()).filter((entry) => entry.parentId === parentId)

const namesIn = (tree: SafeTree, parentId: string | null, except?: string) =>
  new Set(childrenOf(tree, parentId).flatMap(({ id, name }) => (id === except ? [] : [nameKey(name)])))

/** The folder with its ancestors, starting at the top; empty for the top level and for a folder that is gone. */
export function pathTo(tree: SafeTree, folderId: string | null): SafeEntry[] {
  const path: SafeEntry[] = []
  for (let id = folderId; id !== null && path.length <= tree.size; ) {
    const entry = tree.get(id)
    if (!entry || entry.file) return []
    path.unshift(entry)
    id = entry.parentId
  }
  return path
}

function assertFolder(tree: SafeTree, folderId: string | null) {
  if (folderId !== null && pathTo(tree, folderId).length === 0) throw new UserError(t('safes.folderGone'))
}

export function groupByParent(tree: SafeTree): ReadonlyMap<string | null, readonly SafeEntry[]> {
  const byParent = new Map<string | null, SafeEntry[]>()
  for (const entry of tree.values()) {
    const siblings = byParent.get(entry.parentId)
    if (siblings) siblings.push(entry)
    else byParent.set(entry.parentId, [entry])
  }
  return byParent
}

/** The entries with everything below them. */
export function withDescendants(tree: SafeTree, ids: Iterable<string>): SafeEntry[] {
  const byParent = groupByParent(tree)
  const found = new Map<string, SafeEntry>()
  const visit = (entry: SafeEntry | undefined) => {
    if (!entry || found.has(entry.id)) return
    found.set(entry.id, entry)
    byParent.get(entry.id)?.forEach(visit)
  }
  for (const id of ids) visit(tree.get(id))
  return Array.from(found.values())
}

/** Leaves out entries inside a folder that is listed too, because they follow it. */
export const withoutInner = (tree: SafeTree, ids: readonly string[]): string[] => {
  const listed = new Set(ids)
  return ids.filter((id) => !pathTo(tree, tree.get(id)?.parentId ?? null).some((folder) => listed.has(folder.id)))
}

export function folderSizes(tree: SafeTree): Map<string, number> {
  const sizes = new Map<string, number>()
  for (const { id, parentId, file } of tree.values()) {
    if (!file && !sizes.has(id)) sizes.set(id, 0)
    if (!file) continue
    for (let folder = parentId; folder !== null; folder = tree.get(folder)?.parentId ?? null) {
      sizes.set(folder, (sizes.get(folder) ?? 0) + file.size)
    }
  }
  return sizes
}

/** Adds entries whose name is taken under a numbered name; a parent may be part of the same list, before its children. */
export const addEntries =
  (entries: readonly SafeEntry[]): SafeBuild =>
  (tree) => {
    const next = new Map(tree)
    const add: SafeFile[] = []
    const taken = new Map<string | null, Set<string>>()
    for (const entry of entries) {
      if (next.has(entry.id)) continue
      assertFolder(next, entry.parentId)
      const names = taken.get(entry.parentId) ?? namesIn(next, entry.parentId)
      const name = uniqueName(entry.name, names)
      names.add(nameKey(name))
      taken.set(entry.parentId, names)
      next.set(entry.id, { ...entry, name })
      if (entry.file) add.push(entry.file)
    }
    return next.size === tree.size ? { tree } : { tree: next, add }
  }

export const createFolder =
  (id: string, parentId: string | null, name: string): SafeBuild =>
  (tree) => {
    if (tree.has(id)) return { tree }
    if (namesIn(tree, parentId).has(nameKey(name))) throw new UserError(t('files.nameTaken'))
    const now = Date.now()
    return addEntries([{ id, parentId, name, modified: now, added: now, file: null }])(tree)
  }

export const renameEntry =
  (id: string, name: string): SafeBuild =>
  (tree) => {
    const entry = tree.get(id)
    if (!entry) throw new UserError(t('errors.itemNotFound'))
    if (entry.name === name) return { tree }
    if (namesIn(tree, entry.parentId, id).has(nameKey(name))) throw new UserError(t('files.nameTaken'))
    return { tree: new Map(tree).set(id, { ...entry, name }) }
  }

export const describeEntry =
  (id: string, description: string): SafeBuild =>
  (tree) => {
    const entry = tree.get(id)
    if (!entry) throw new UserError(t('errors.itemNotFound'))
    if ((entry.description ?? '') === description) return { tree }
    return { tree: new Map(tree).set(id, { ...entry, description }) }
  }

export const moveEntries =
  (ids: readonly string[], parentId: string | null): SafeBuild =>
  (tree) => {
    assertFolder(tree, parentId)
    const above = new Set(pathTo(tree, parentId).map(({ id }) => id))
    const names = namesIn(tree, parentId)
    const moved = ids.flatMap((id) => tree.get(id) ?? []).filter((entry) => entry.parentId !== parentId)
    if (moved.length === 0) return { tree }
    if (moved.some(({ id }) => above.has(id))) throw new UserError(t('safes.intoItself'))
    const next = new Map(tree)
    for (const entry of moved) {
      const name = uniqueName(entry.name, names)
      names.add(nameKey(name))
      next.set(entry.id, { ...entry, parentId, name })
    }
    return { tree: next }
  }

export const removeEntries =
  (ids: readonly string[]): SafeBuild =>
  (tree) => {
    const gone = withDescendants(tree, ids)
    if (gone.length === 0) return { tree }
    const next = new Map(tree)
    gone.forEach(({ id }) => next.delete(id))
    return { tree: next, remove: gone.flatMap(({ file }) => file ?? []) }
  }
