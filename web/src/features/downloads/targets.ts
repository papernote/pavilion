import { UserError } from '@/features/files/errors'
import { nameKey, toLocalName, uniqueName } from '@/features/files/names'
import { type ByteSink, collectBlob, readContent, type ReadOptions, type RemoteFile } from '@/features/files/remoteFile'
import { t } from '@/i18n'
import { DOWNLOAD_MIME, newId } from '@/services/crypto'
import { formatBytes } from '@/utils/formatBytes'
import { Semaphore } from '@/utils/pool'
import { type Archive, readArchive } from './archive'
import { canUsePrivateStorage, OFFER_LIFETIME, withTemporaryFile } from './temporaryFiles'

export { removeTemporaryDownloads } from './temporaryFiles'

// The TypeScript DOM library does not cover the pickers.
interface FileSystemPickers {
  showSaveFilePicker?: (options: { suggestedName: string }) => Promise<FileSystemFileHandle>
  showDirectoryPicker?: (options: { mode: 'readwrite' }) => Promise<FileSystemDirectoryHandle>
}

const pickers = () => window as unknown as FileSystemPickers

/** Smaller files are collected in memory and saved without a dialog. */
export const DIRECT_LIMIT = 64 * 1024 * 1024
/** Used where the browser cannot write to disk while decrypting. */
export const MEMORY_LIMIT = 1024 * 1024 * 1024

export type Downloadable = RemoteFile | Archive
export type Save = (source: Downloadable, options: ReadOptions) => Promise<void>

const read = (source: Downloadable, sink: ByteSink, options: ReadOptions): Promise<unknown> =>
  'entries' in source ? readArchive(source, sink, options) : readContent(source, sink, options)

/** Uses the generic type, so the browser never interprets the content. */
function offer(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = toLocalName(name)
  document.body.append(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), OFFER_LIFETIME)
}

const saveFromMemory: Save = async (file, options) => {
  if (file.size > MEMORY_LIMIT) {
    throw new UserError(t('transfers.tooLargeForBrowser', { size: formatBytes(MEMORY_LIMIT) }))
  }
  offer(await collectBlob((sink) => read(file, sink, options), DOWNLOAD_MIME, Math.max(file.size, DIRECT_LIMIT)), file.name)
}

/** The browser keeps writes in a temporary file until close, which runs only after verification. */
async function writeVerified(handle: FileSystemFileHandle, file: Downloadable, options: ReadOptions) {
  const writable = await handle.createWritable()
  await read(
    file,
    {
      write: (plaintext) => writable.write(plaintext),
      complete: () => writable.close(),
      abort: () => writable.abort().catch(() => undefined),
    },
    options,
  )
}

/** Removes the empty file that the picker created, but never one that had content before. */
async function removeIfEmpty(handle: FileSystemFileHandle) {
  try {
    if ((await handle.getFile()).size === 0) await (handle as { remove?: () => Promise<void> }).remove?.()
  } catch {
    // The empty file stays, which is harmless.
  }
}

const saveToHandle =
  (handle: FileSystemFileHandle): Save =>
  async (file, options) => {
    try {
      await writeVerified(handle, file, options)
    } catch (error) {
      await removeIfEmpty(handle)
      throw error
    }
  }

const saveThroughPrivateStorage: Save = (file, options) =>
  withTemporaryFile(newId(), async (handle) => {
    await writeVerified(handle, file, options)
    const stored = await handle.getFile()
    offer(stored.slice(0, stored.size, DOWNLOAD_MIME), file.name)
  })

/** Call it directly in a click handler, because pickers need a fresh user gesture; null means canceled. */
export async function chooseSave(file: Downloadable): Promise<Save | null> {
  if (file.size <= DIRECT_LIMIT) return saveFromMemory
  const { showSaveFilePicker } = pickers()
  if (!showSaveFilePicker) return canUsePrivateStorage() ? saveThroughPrivateStorage : saveFromMemory
  try {
    return saveToHandle(await showSaveFilePicker.call(window, { suggestedName: toLocalName(file.name) }))
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') return null
    return canUsePrivateStorage() ? saveThroughPrivateStorage : saveFromMemory
  }
}

/** For several files at once, without a dialog for each. */
export const chooseSaveWithoutDialog = (file: RemoteFile): Save =>
  file.size > DIRECT_LIMIT && canUsePrivateStorage() ? saveThroughPrivateStorage : saveFromMemory

export const canSaveFolders = () => typeof pickers().showDirectoryPicker === 'function'

export async function pickFolder(): Promise<FileSystemDirectoryHandle | null> {
  try {
    return (await pickers().showDirectoryPicker?.call(window, { mode: 'readwrite' })) ?? null
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') return null
    throw new UserError(t('transfers.folderNotAllowed'))
  }
}

async function exists(folder: FileSystemDirectoryHandle, name: string): Promise<boolean> {
  try {
    await folder.getFileHandle(name)
    return true
  } catch (error) {
    if (error instanceof DOMException && error.name === 'NotFoundError') return false
    return true
  }
}

const naming = new Semaphore(1)

/** Creates the entry at once under a free name, so that parallel downloads never choose the same one. */
const createFree = <T,>(folder: FileSystemDirectoryHandle, wanted: string, create: (name: string) => Promise<T>) =>
  naming.use(async () => {
    const taken = new Set<string>()
    for (;;) {
      const name = uniqueName(toLocalName(wanted), taken)
      if (!(await exists(folder, name))) return { name, handle: await create(name) }
      taken.add(nameKey(name))
      if (taken.size > 1000) throw new UserError(t('transfers.tooManyNamed', { name: wanted }))
    }
  })

export async function createLocalFolder(parent: FileSystemDirectoryHandle, wanted: string): Promise<FileSystemDirectoryHandle> {
  return (await createFree(parent, wanted, (name) => parent.getDirectoryHandle(name, { create: true }))).handle
}

export const saveInFolder =
  (folder: FileSystemDirectoryHandle): Save =>
  async (file, options) => {
    options.signal.throwIfAborted()
    const { name, handle } = await createFree(folder, file.name, (free) => folder.getFileHandle(free, { create: true }))
    try {
      await writeVerified(handle, file, options)
    } catch (error) {
      await folder.removeEntry(name).catch(() => undefined)
      throw error
    }
  }
