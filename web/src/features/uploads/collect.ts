import { toStoredName } from '@/features/files/names'

export interface CollectedFile {
  file: File
  /** Names of the folders above the file, relative to the upload target. */
  path: string[]
}

export interface Collected {
  files: CollectedFile[]
  /** Folders without files, which would otherwise be lost. */
  folders: string[][]
  /** Local files and folders the browser could not read. */
  unreadable: number
}

export function collectFromInput(files: Iterable<File>): Collected {
  return {
    files: Array.from(files, (file) => ({
      file,
      path: file.webkitRelativePath.split('/').slice(0, -1).map(toStoredName),
    })),
    folders: [],
    unreadable: 0,
  }
}

const readFile = (entry: FileSystemFileEntry) =>
  new Promise<File>((resolve, reject) => {
    entry.file(resolve, reject)
  })

async function readFolder(entry: FileSystemDirectoryEntry): Promise<FileSystemEntry[]> {
  const reader = entry.createReader()
  const entries: FileSystemEntry[] = []
  // Browsers return at most 100 entries per call and an empty list at the end.
  for (;;) {
    const part = await new Promise<FileSystemEntry[]>((resolve, reject) => {
      reader.readEntries(resolve, reject)
    })
    if (part.length === 0) return entries
    entries.push(...part)
  }
}

/** Call it inside the drop handler, because the browser clears the data right afterwards. */
export async function collectFromDrop(data: DataTransfer): Promise<Collected> {
  const sources = Array.from(data.items)
    .filter((item) => item.kind === 'file')
    .map((item) => item.webkitGetAsEntry() ?? item.getAsFile())
  const collected: Collected = { files: [], folders: [], unreadable: 0 }

  const visit = async (entry: FileSystemEntry, path: string[]): Promise<void> => {
    if (entry.isFile) {
      collected.files.push({ file: await readFile(entry as FileSystemFileEntry), path })
      return
    }
    const inside = [...path, toStoredName(entry.name)]
    const entries = await readFolder(entry as FileSystemDirectoryEntry)
    if (entries.length === 0) collected.folders.push(inside)
    for (const child of entries) await tryVisit(child, inside)
  }

  const tryVisit = async (entry: FileSystemEntry, path: string[]) => {
    try {
      await visit(entry, path)
    } catch {
      collected.unreadable++
    }
  }

  for (const source of sources) {
    if (source instanceof File) collected.files.push({ file: source, path: [] })
    else if (source) await tryVisit(source, [])
  }
  return collected
}
