import { equalBytes, sha256, type Bytes } from './bytes'
import { assertId } from './contexts'
import { AccountNameMismatchError, CryptoError, FormatError, PinnedKeyMismatchError, VaultRollbackError } from './errors'
import { PUBLIC_KEY_LENGTH, type DeviceKeyPair } from './keyPairs'
import type { VaultKey } from './keys'
import type { UploadState } from './upload'

const DATABASE = 'pavilion-keys'
const STORES = ['devices', 'accountPins', 'uploads', 'chunkHashes', 'staged', 'stagedChunks'] as const
type StoreName = (typeof STORES)[number]

export interface StoredDevice {
  deviceId: string
  keyPair: DeviceKeyPair
}

interface DeviceRecord {
  userId: string
  active?: StoredDevice
  candidate?: StoredDevice
}

interface PinRecord {
  userId: string
  publicKey: Bytes
  /** Missing until the account is proven to be the user's own. */
  username?: string
  /** The newest vault version that was opened here. */
  vaultVersion?: number
  /** SHA-256 of the vault key of that version. */
  vaultKeyHash?: Bytes
  /** The newest index revision by safe ID, which shows when the server returns an old one. */
  safeRevisions?: Record<string, number>
}

interface ChunkHashRecord {
  userId: string
  contentId: string
  index: number
  hash: Bytes
  /** Sealed under the node key. */
  plaintextHash?: Bytes
}

/** A sealed file that the service worker can upload without any key; sw.ts reads these records. */
export interface StagedUpload {
  userId: string
  contentId: string
  chunkCount: number
  /** The commit request as JSON. */
  commit: string
}

export interface StagedChunk {
  record: Bytes
  hash: Bytes
  /** Sealed under the node key. */
  plaintextHash: Bytes
}

interface StagedChunkRecord extends StagedChunk {
  userId: string
  contentId: string
  index: number
}

function request<T>(pending: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    pending.onsuccess = () => resolve(pending.result)
    pending.onerror = () => reject(pending.error ?? new CryptoError('Key store request failed'))
  })
}

// An array sorts after every number, so this covers all indexes of one upload.
const chunkRange = (userId: string, contentId: string) =>
  IDBKeyRange.bound([userId, contentId], [userId, contentId, []])

const userRange = (userId: string) => IDBKeyRange.bound([userId], [userId, []])

function checkNameConflict(pins: PinRecord[], userId: string, username: string): void {
  const conflicts = pins.some((pin) =>
    pin.userId === userId ? pin.username !== undefined && pin.username !== username : pin.username === username,
  )
  if (conflicts) throw new AccountNameMismatchError()
}

function checkDevice({ deviceId, keyPair }: StoredDevice): StoredDevice {
  if (keyPair.keys.privateKey.extractable) {
    throw new CryptoError('Device private key must not be extractable')
  }
  return { deviceId: assertId(deviceId), keyPair }
}

export class KeyStore {
  private readonly database: IDBDatabase

  private constructor(database: IDBDatabase) {
    this.database = database
  }

  static async open(): Promise<KeyStore> {
    const opening = indexedDB.open(DATABASE, 2)
    opening.onupgradeneeded = ({ oldVersion }) => {
      const database = opening.result
      database.createObjectStore('staged', { keyPath: ['userId', 'contentId'] })
      database.createObjectStore('stagedChunks', { keyPath: ['userId', 'contentId', 'index'] })
      if (oldVersion > 0) return
      database.createObjectStore('devices', { keyPath: 'userId' })
      database.createObjectStore('accountPins', { keyPath: 'userId' })
      database.createObjectStore('uploads', { keyPath: ['userId', 'contentId'] })
      database.createObjectStore('chunkHashes', { keyPath: ['userId', 'contentId', 'index'] })
    }
    const database = await request(opening)
    database.onversionchange = () => database.close()
    return new KeyStore(database)
  }

  close(): void {
    this.database.close()
  }

  private async run<T>(
    names: readonly StoreName[],
    mode: IDBTransactionMode,
    work: (store: (name: StoreName) => IDBObjectStore) => Promise<T>,
  ): Promise<T> {
    const transaction = this.database.transaction(names, mode, { durability: 'strict' })
    const committed = new Promise<void>((resolve, reject) => {
      transaction.oncomplete = () => resolve()
      transaction.onabort = () =>
        reject(transaction.error ?? new CryptoError('Key store transaction aborted'))
    })
    committed.catch(() => undefined)
    try {
      const result = await work((name) => transaction.objectStore(name))
      await committed
      return result
    } catch (error) {
      try {
        transaction.abort()
      } catch {
        // The transaction has already finished.
      }
      throw error
    }
  }

  async findDevice(userId: string, deviceId: string): Promise<StoredDevice | null> {
    const record = await this.run(['devices'], 'readonly', (store) =>
      request(store('devices').get(userId) as IDBRequest<DeviceRecord | undefined>),
    )
    return [record?.active, record?.candidate].find((device) => device?.deviceId === deviceId) ?? null
  }

  private updateDevice(
    userId: string,
    update: (record: DeviceRecord) => DeviceRecord,
  ): Promise<void> {
    return this.run(['devices'], 'readwrite', async (store) => {
      const devices = store('devices')
      const found = await request(devices.get(userId) as IDBRequest<DeviceRecord | undefined>)
      await request(devices.put(update(found ?? { userId })))
    })
  }

  /** Never replaces the active key pair. */
  async saveCandidateDevice(userId: string, device: StoredDevice): Promise<void> {
    assertId(userId)
    const candidate = checkDevice(device)
    await this.updateDevice(userId, (record) => ({ ...record, candidate }))
  }

  /** Call once the server is known to have accepted the candidate device. */
  async activateDevice(userId: string, deviceId: string): Promise<void> {
    await this.updateDevice(userId, ({ active, candidate, ...record }) => {
      if (candidate?.deviceId === deviceId) return { ...record, active: candidate }
      if (active?.deviceId === deviceId) return { ...record, active, ...(candidate && { candidate }) }
      throw new CryptoError('Unknown device')
    })
  }

  async getPinnedAccountKey(userId: string): Promise<Bytes | null> {
    const pin = await this.run(['accountPins'], 'readonly', (store) =>
      request(store('accountPins').get(userId) as IDBRequest<PinRecord | undefined>),
    )
    return pin?.publicKey ?? null
  }

  async pinAccountKey(userId: string, publicKey: Bytes): Promise<void> {
    assertId(userId)
    if (publicKey.length !== PUBLIC_KEY_LENGTH) throw new FormatError('Invalid public key')
    await this.run(['accountPins'], 'readwrite', async (store) => {
      const pins = store('accountPins')
      const pin = await request(pins.get(userId) as IDBRequest<PinRecord | undefined>)
      if (pin && !equalBytes(pin.publicKey, publicKey)) {
        throw new PinnedKeyMismatchError('A different account key is already pinned')
      }
      await request(pins.put({ ...pin, userId, publicKey } satisfies PinRecord))
    })
  }

  /** Throws for a vault that is older than one opened here before. */
  async checkVaultVersion(userId: string, version: number): Promise<void> {
    const pin = (await this.readPins()).find((known) => known.userId === userId)
    if (version < (pin?.vaultVersion ?? 0)) throw new VaultRollbackError()
  }

  /** A device envelope proves nothing after a rotation, because the account key that sealed it never changes. */
  async isPinnedVault(userId: string, version: number, vaultKey: VaultKey): Promise<boolean> {
    const hash = await sha256(vaultKey)
    const pin = (await this.readPins()).find((known) => known.userId === userId)
    return pin?.vaultVersion === version && pin.vaultKeyHash !== undefined && equalBytes(pin.vaultKeyHash, hash)
  }

  /** Call only with a vault key from the password, the recovery key or this browser itself. */
  async pinVault(userId: string, version: number, vaultKey: VaultKey): Promise<void> {
    const vaultKeyHash = await sha256(vaultKey)
    await this.run(['accountPins'], 'readwrite', async (store) => {
      const pins = store('accountPins')
      const pin = await request(pins.get(userId) as IDBRequest<PinRecord | undefined>)
      if (!pin) throw new CryptoError('Unknown account')
      if (version < (pin.vaultVersion ?? 0)) throw new VaultRollbackError()
      await request(pins.put({ ...pin, vaultVersion: version, vaultKeyHash } satisfies PinRecord))
    })
  }

  /** The index revision of a safe that was last seen here, or 0. */
  async getSafeRevision(userId: string, safeId: string): Promise<number> {
    const pin = (await this.readPins()).find((known) => known.userId === userId)
    return pin?.safeRevisions?.[safeId] ?? 0
  }

  /** Never goes back, so that the warning about an old index stays; null forgets the safe. */
  async setSafeRevision(userId: string, safeId: string, revision: number | null): Promise<void> {
    assertId(safeId)
    await this.run(['accountPins'], 'readwrite', async (store) => {
      const pins = store('accountPins')
      const pin = await request(pins.get(userId) as IDBRequest<PinRecord | undefined>)
      if (!pin) return
      const others = Object.entries(pin.safeRevisions ?? {}).filter(([id]) => id !== safeId)
      const newest = revision === null ? null : Math.max(revision, pin.safeRevisions?.[safeId] ?? 0)
      const safeRevisions = Object.fromEntries(newest === null ? others : [...others, [safeId, newest]])
      await request(pins.put({ ...pin, safeRevisions } satisfies PinRecord))
    })
  }

  private readPins(): Promise<PinRecord[]> {
    return this.run(['accountPins'], 'readonly', (store) =>
      request(store('accountPins').getAll() as IDBRequest<PinRecord[]>),
    )
  }

  /** Whether this browser ever tied a username to an account. */
  async knowsAccount(): Promise<boolean> {
    return (await this.readPins()).some(({ username }) => username !== undefined)
  }

  /** Throws if the name belongs to another account; false means it is not tied to this one yet. */
  async checkAccountName(userId: string, username: string): Promise<boolean> {
    const pins = await this.readPins()
    checkNameConflict(pins, userId, username)
    return pins.some((pin) => pin.userId === userId && pin.username === username)
  }

  /** Ties the username to a pinned account; only registration and account recovery may take over a name. */
  async nameAccount(userId: string, username: string, takeOver = false): Promise<void> {
    await this.run(['accountPins'], 'readwrite', async (store) => {
      const pins = store('accountPins')
      const known = await request(pins.getAll() as IDBRequest<PinRecord[]>)
      if (!known.some((pin) => pin.userId === userId)) throw new CryptoError('Unknown account')
      if (!takeOver) checkNameConflict(known, userId, username)
      for (const { username: name, ...pin } of known) {
        if (pin.userId === userId) await request(pins.put({ ...pin, username } satisfies PinRecord))
        else if (name === username) await request(pins.put(pin satisfies PinRecord))
      }
    })
  }

  async saveUpload(state: UploadState): Promise<void> {
    // Copied field by field so that no plaintext key or file name can slip in.
    const record: UploadState = {
      userId: assertId(state.userId),
      contentId: assertId(state.contentId),
      nodeId: assertId(state.nodeId),
      vaultVersion: state.vaultVersion,
      chunkSize: state.chunkSize,
      sourceSize: state.sourceSize,
      sourceModified: state.sourceModified,
      nodeKeyEnvelope: state.nodeKeyEnvelope,
      contentKeyEnvelope: state.contentKeyEnvelope,
      ...(state.replaced && {
        replaced: {
          id: assertId(state.replaced.id),
          parentId: state.replaced.parentId === null ? null : assertId(state.replaced.parentId),
          contentId: assertId(state.replaced.contentId),
        },
      }),
    }
    await this.run(['uploads'], 'readwrite', (store) => request(store('uploads').put(record)))
  }

  async listUploads(userId: string): Promise<UploadState[]> {
    return this.run(['uploads'], 'readonly', (store) =>
      request(store('uploads').getAll(userRange(userId)) as IDBRequest<UploadState[]>),
    )
  }

  /** Call after the server acknowledged the record with this hash. */
  async saveChunkHash(
    userId: string,
    contentId: string,
    index: number,
    hash: Bytes,
    plaintextHash?: Bytes,
  ): Promise<void> {
    if (hash.length !== 32) throw new FormatError('Invalid chunk hash')
    await this.run(['uploads', 'chunkHashes'], 'readwrite', async (store) => {
      if (!(await request(store('uploads').get([userId, contentId])))) {
        throw new CryptoError('Unknown upload')
      }
      const record: ChunkHashRecord = { userId, contentId, index, hash, ...(plaintextHash && { plaintextHash }) }
      await request(store('chunkHashes').put(record))
    })
  }

  private chunkRecords(userId: string, contentId: string): Promise<ChunkHashRecord[]> {
    return this.run(['chunkHashes'], 'readonly', (store) =>
      request(
        store('chunkHashes').getAll(chunkRange(userId, contentId)) as IDBRequest<ChunkHashRecord[]>,
      ),
    )
  }

  async getChunkHashes(userId: string, contentId: string): Promise<Map<number, Bytes>> {
    const records = await this.chunkRecords(userId, contentId)
    return new Map(records.map(({ index, hash }) => [index, hash]))
  }

  /** The sealed hashes of what each acknowledged chunk contained. */
  async getPlaintextHashes(userId: string, contentId: string): Promise<Map<number, Bytes>> {
    const records = await this.chunkRecords(userId, contentId)
    return new Map(records.flatMap(({ index, plaintextHash }) => (plaintextHash ? [[index, plaintextHash] as const] : [])))
  }

  async deleteUpload(userId: string, contentId: string): Promise<void> {
    await this.run(['uploads', 'chunkHashes', 'staged', 'stagedChunks'], 'readwrite', async (store) => {
      await request(store('uploads').delete([userId, contentId]))
      await request(store('chunkHashes').delete(chunkRange(userId, contentId)))
      await request(store('staged').delete([userId, contentId]))
      await request(store('stagedChunks').delete(chunkRange(userId, contentId)))
    })
  }

  /** Fails for an upload that was cancelled meanwhile, so that nothing is left behind. */
  private async putStaged(name: 'staged' | 'stagedChunks', record: StagedUpload | StagedChunkRecord): Promise<void> {
    await this.run(['uploads', name], 'readwrite', async (store) => {
      if (!(await request(store('uploads').get([record.userId, record.contentId])))) throw new CryptoError('Unknown upload')
      await request(store(name).put(record))
    })
  }

  async stageChunk(userId: string, contentId: string, index: number, chunk: StagedChunk): Promise<void> {
    const { record, hash, plaintextHash } = chunk
    await this.putStaged('stagedChunks', { userId, contentId, index, record, hash, plaintextHash })
  }

  /** Call once every chunk is staged, because the service worker may start right away. */
  async stageUpload({ userId, contentId, chunkCount, commit }: StagedUpload): Promise<void> {
    await this.putStaged('staged', { userId, contentId, chunkCount, commit })
  }

  async isStaged(userId: string, contentId: string): Promise<boolean> {
    const found = await this.run(['staged'], 'readonly', (store) =>
      request(store('staged').get([userId, contentId]) as IDBRequest<StagedUpload | undefined>),
    )
    return found !== undefined
  }

  async getStagedChunk(userId: string, contentId: string, index: number): Promise<StagedChunk | null> {
    const found = await this.run(['stagedChunks'], 'readonly', (store) =>
      request(store('stagedChunks').get([userId, contentId, index]) as IDBRequest<StagedChunk | undefined>),
    )
    return found ?? null
  }

  async unstage(userId: string, contentId: string): Promise<void> {
    await this.run(['staged', 'stagedChunks'], 'readwrite', async (store) => {
      await request(store('staged').delete([userId, contentId]))
      await request(store('stagedChunks').delete(chunkRange(userId, contentId)))
    })
  }

  /** Destroys the device key; the user then needs the password or the recovery key. */
  async forgetUser(userId: string): Promise<void> {
    await this.run(STORES, 'readwrite', async (store) => {
      await request(store('devices').delete(userId))
      await request(store('accountPins').delete(userId))
      await request(store('uploads').delete(userRange(userId)))
      await request(store('chunkHashes').delete(userRange(userId)))
      await request(store('staged').delete(userRange(userId)))
      await request(store('stagedChunks').delete(userRange(userId)))
    })
  }
}

/** Resolves to false without running the work when another tab already drives this upload. */
export async function withUploadLock(
  contentId: string,
  work: () => Promise<void>,
): Promise<boolean> {
  return navigator.locks.request(
    `pavilion-upload-${assertId(contentId)}`,
    { ifAvailable: true },
    async (lock) => {
      if (!lock) return false
      await work()
      return true
    },
  )
}
