import { describeError, UserError } from '@/features/files/errors'
import { nameKey, toDisplayName, toLocalName, uniqueName } from '@/features/files/names'
import type { TreeNode } from '@/features/files/operations'
import { type ByteSink, readContent, type ReadOptions, remoteFile, type RemoteFile } from '@/features/files/remoteFile'
import { t } from '@/i18n'
import { ReadAhead } from './readAhead'
import { createZip, type Zip, type ZipEntry } from './zip'

interface ArchiveEntry extends Omit<ZipEntry, 'read'> {
  file: RemoteFile | null
}

/** Several files and folders that are saved as one ZIP file, built in the browser. */
export interface Archive {
  name: string
  size: number
  entries: readonly ArchiveEntry[]
  /** Set for items from a vault, also when none of them is a file. */
  safeId?: string | undefined
}

const toZip = (entries: readonly ArchiveEntry[], read: (file: RemoteFile) => ZipEntry['read']): Zip =>
  createZip(entries.map(({ file, ...entry }) => ({ ...entry, read: file && read(file) })))

/** Unreadable items are left out and counted. */
export function createArchive(trees: readonly TreeNode[], safeId?: string): { archive: Archive; skipped: number } {
  const entries: ArchiveEntry[] = []
  let skipped = 0
  const add = (nodes: readonly TreeNode[], parent: string) => {
    const taken = new Set<string>()
    for (const { item, children, file: known } of nodes) {
      const file = item.readable && item.kind === 'file' ? (known ?? remoteFile(item)) : null
      if (!item.readable || (item.kind === 'file' && !file)) {
        skipped++
        continue
      }
      const name = uniqueName(toLocalName(item.meta.name), taken)
      taken.add(nameKey(name))
      const path = parent + name
      entries.push({ path: file ? path : `${path}/`, size: file?.size ?? 0, modified: item.modified, file })
      add(children, `${path}/`)
    }
  }
  add(trees, '')
  if (entries.length === 0) throw new UserError(t('transfers.nothingReadable'))
  const [only] = trees
  const name = trees.length === 1 && only?.item.readable ? `${only.item.meta.name}.zip` : t('transfers.archiveName')
  try {
    return { archive: { name, size: toZip(entries, () => () => Promise.resolve()).size, entries, safeId }, skipped }
  } catch (error) {
    if (error instanceof RangeError) throw new UserError(t('transfers.nestedTooDeeply'))
    throw error
  }
}

/** The sink completes only after every file in the archive has passed all its checks. */
export async function readArchive({ entries }: Archive, sink: ByteSink, options: ReadOptions): Promise<void> {
  const { onProgress } = options
  const stop = new AbortController()
  const signal = AbortSignal.any([options.signal, stop.signal])
  const ahead = new ReadAhead(entries.flatMap(({ file }) => file ?? []), signal)
  let position = 0
  let done = 0
  const write = async (part: Uint8Array<ArrayBuffer>) => {
    signal.throwIfAborted()
    await sink.write(part)
    done += part.length
    onProgress?.(done)
  }
  const read = (file: RemoteFile) => async (pass: typeof write) => {
    try {
      const fetched = ahead.open(position++)
      await readContent(fetched, { write: pass, complete: () => undefined, abort: () => undefined }, { ...options, signal, onProgress: undefined })
    } catch (error) {
      if (signal.aborted || error instanceof DOMException) throw error
      throw new UserError(t('transfers.fileProblem', { name: toDisplayName(file.name), problem: describeError(error) }))
    }
  }
  try {
    await toZip(entries, read).writeTo(write)
    signal.throwIfAborted()
    await sink.complete()
  } catch (error) {
    stop.abort()
    await sink.abort(error)
    throw error
  } finally {
    stop.abort()
    ahead.close()
  }
}
