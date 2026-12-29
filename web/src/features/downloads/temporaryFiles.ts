const FOLDER = 'pavilion-downloads'
/** Time that the browser gets to finish saving a file that was offered to it. */
export const OFFER_LIFETIME = 60_000

const lockName = (name: string) => `${FOLDER}-${name}`
const releases = new Set<() => void>()

export const canUsePrivateStorage = () =>
  'storage' in navigator &&
  'getDirectory' in navigator.storage &&
  typeof FileSystemFileHandle !== 'undefined' &&
  'createWritable' in FileSystemFileHandle.prototype

const openFolder = async (create: boolean) =>
  (await navigator.storage.getDirectory()).getDirectoryHandle(FOLDER, { create })

function keepOffered(): Promise<void> {
  const offeredAt = Date.now()
  return new Promise((resolve) => {
    const finish = () => {
      releases.delete(release)
      resolve()
    }
    let timer = setTimeout(finish, OFFER_LIFETIME * 10)
    const release = () => {
      clearTimeout(timer)
      timer = setTimeout(finish, Math.max(0, offeredAt + OFFER_LIFETIME - Date.now()))
    }
    releases.add(release)
  })
}

/** Resolves once the file was offered and deletes it later; the lock tells other tabs that it is in use. */
export async function withTemporaryFile(name: string, fill: (handle: FileSystemFileHandle) => Promise<void>): Promise<void> {
  const folder = await openFolder(true)
  let offered: () => void = () => undefined
  const result = new Promise<void>((resolve) => {
    offered = resolve
  })
  const work = navigator.locks.request(lockName(name), async () => {
    try {
      await fill(await folder.getFileHandle(name, { create: true }))
      offered()
      await keepOffered()
    } finally {
      await folder.removeEntry(name).catch(() => undefined)
    }
  })
  work.catch(() => undefined)
  await Promise.race([result, work])
}

/** Deletes the decrypted files of this tab as soon as the browser had time to save them. */
export function releaseTemporaryDownloads() {
  releases.forEach((release) => release())
}

/** Deletes decrypted temporary files that a closed tab left behind. */
export async function removeTemporaryDownloads(): Promise<void> {
  if (!canUsePrivateStorage()) return
  try {
    const folder = await openFolder(false)
    const names: string[] = []
    for await (const name of (folder as unknown as { keys: () => AsyncIterable<string> }).keys()) names.push(name)
    for (const name of names) {
      await navigator.locks.request(lockName(name), { ifAvailable: true }, async (lock) => {
        if (lock) await folder.removeEntry(name)
      })
    }
  } catch {
    // Tried again at the next start.
  }
}
