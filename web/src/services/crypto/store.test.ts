import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from './index'
import { FakeIndexedDb, FakeKeyRange } from './testing/fakeIndexedDb'

let fake: FakeIndexedDb

beforeEach(() => {
  fake = new FakeIndexedDb()
  vi.stubGlobal('indexedDB', fake)
  vi.stubGlobal('IDBKeyRange', FakeKeyRange)
})

// Structured clones come from another realm than jsdom's Uint8Array, so compare text.
const hex = (bytes: api.Bytes | null | undefined) => api.toHex(bytes ?? new Uint8Array())

const newDevice = async () => ({
  deviceId: api.newId(),
  keyPair: await api.generateDeviceKeyPair(),
})

describe('KeyStore', () => {
  it('keeps the active device until the candidate is accepted', async () => {
    const store = await api.KeyStore.open()
    const userId = api.newId()
    const [first, second] = [await newDevice(), await newDevice()]
    expect(await store.findDevice(userId, first.deviceId)).toBeNull()
    await store.saveCandidateDevice(userId, first)
    await store.activateDevice(userId, first.deviceId)
    await store.saveCandidateDevice(userId, second)
    for (const { deviceId } of [first, second]) {
      expect((await store.findDevice(userId, deviceId))?.deviceId).toBe(deviceId)
    }
    await expect(store.activateDevice(userId, api.newId())).rejects.toThrow(api.CryptoError)
    await store.activateDevice(userId, second.deviceId)
    const active = await store.findDevice(userId, second.deviceId)
    expect(hex(active?.keyPair.publicKey)).toBe(hex(second.keyPair.publicKey))
    expect(active?.keyPair.keys.privateKey.extractable).toBe(false)
    expect(await store.findDevice(userId, first.deviceId)).toBeNull()
    expect(await store.findDevice(api.newId(), second.deviceId)).toBeNull()
  })

  it('refuses extractable private keys', async () => {
    const store = await api.KeyStore.open()
    const keys = await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, true, [
      'deriveBits',
    ])
    const device = await newDevice()
    await expect(
      store.saveCandidateDevice(api.newId(), { ...device, keyPair: { ...device.keyPair, keys } }),
    ).rejects.toThrow('extractable')
  })

  it('treats a changed account key as an error and keeps the pin', async () => {
    const store = await api.KeyStore.open()
    const userId = api.newId()
    const [a, b] = [await newDevice(), await newDevice()]
    await store.pinAccountKey(userId, a.keyPair.publicKey)
    await store.pinAccountKey(userId, a.keyPair.publicKey)
    await expect(store.pinAccountKey(userId, b.keyPair.publicKey)).rejects.toThrow(
      api.PinnedKeyMismatchError,
    )
    expect(hex(await store.getPinnedAccountKey(userId))).toBe(hex(a.keyPair.publicKey))
  })

  it('knows a vault key only by its version and never goes back', async () => {
    const store = await api.KeyStore.open()
    const userId = api.newId()
    const [first, second] = [api.generateVaultKey(), api.generateVaultKey()]
    await store.pinAccountKey(userId, (await newDevice()).keyPair.publicKey)
    expect(await store.isPinnedVault(userId, 1, first)).toBe(false)
    await store.pinVault(userId, 1, first)
    expect(await store.isPinnedVault(userId, 1, first)).toBe(true)
    expect(await store.isPinnedVault(userId, 1, second)).toBe(false)
    expect(await store.isPinnedVault(userId, 2, first)).toBe(false)
    await store.pinVault(userId, 2, second)
    await expect(store.pinVault(userId, 1, first)).rejects.toThrow(api.VaultRollbackError)
    expect(await store.isPinnedVault(userId, 2, second)).toBe(true)
  })

  it('keeps the newest revision of a safe until the safe is gone', async () => {
    const store = await api.KeyStore.open()
    const [userId, safeId] = [api.newId(), api.newId()]
    await store.pinAccountKey(userId, (await newDevice()).keyPair.publicKey)
    for (const revision of [9, 3]) {
      await store.setSafeRevision(userId, safeId, revision)
      expect(await store.getSafeRevision(userId, safeId)).toBe(9)
    }
    await store.setSafeRevision(userId, safeId, null)
    expect(await store.getSafeRevision(userId, safeId)).toBe(0)
  })

  it('ties a username to one account until registration or recovery takes it over', async () => {
    const store = await api.KeyStore.open()
    const [ada, eve] = [api.newId(), api.newId()]
    const { keyPair } = await newDevice()
    await expect(store.nameAccount(ada, 'ada')).rejects.toThrow(api.CryptoError)
    for (const userId of [ada, eve]) await store.pinAccountKey(userId, keyPair.publicKey)
    expect(await store.checkAccountName(ada, 'ada')).toBe(false)
    expect(await store.knowsAccount()).toBe(false)
    await store.nameAccount(ada, 'ada')
    expect(await store.checkAccountName(ada, 'ada')).toBe(true)
    expect(await store.knowsAccount()).toBe(true)
    await expect(store.checkAccountName(ada, 'other')).rejects.toThrow(api.AccountNameMismatchError)
    await expect(store.checkAccountName(eve, 'ada')).rejects.toThrow(api.AccountNameMismatchError)
    await expect(store.nameAccount(eve, 'ada')).rejects.toThrow(api.AccountNameMismatchError)
    await store.nameAccount(eve, 'ada', true)
    expect(await store.checkAccountName(eve, 'ada')).toBe(true)
    await expect(store.checkAccountName(ada, 'ada')).rejects.toThrow(api.AccountNameMismatchError)
    expect(hex(await store.getPinnedAccountKey(ada))).toBe(hex(keyPair.publicKey))
  })

  it('resumes an upload and stores no plaintext key', async () => {
    const store = await api.KeyStore.open()
    const vault = api.generateVaultKey()
    const scope = { userId: api.newId(), vaultVersion: 3 }
    const node = { id: api.newId(), key: api.generateNodeKey() }
    const source = { size: 200000, modified: 1767000000000 }
    const upload = await api.prepareUpload(vault, scope, node, source, 65536)
    await store.saveUpload({ ...upload.state, nodeKey: node.key, name: 'secret.txt' } as api.UploadState)
    const hash = await api.sha256(new Uint8Array(1))
    await store.saveChunkHash(scope.userId, upload.state.contentId, 1, hash)

    const saved = JSON.stringify(Array.from(fake.stores.values()))
    for (const key of [vault, node.key, upload.contentKey]) {
      expect(saved).not.toContain(JSON.stringify(key))
    }
    expect(saved).not.toContain('secret.txt')

    const [state] = await store.listUploads(scope.userId)
    if (!state) throw new Error('Upload was not stored')
    const resumed = await api.resumeUpload(vault, scope, state, source)
    expect(resumed?.contentKey).toEqual(upload.contentKey)
    expect(resumed?.nodeKey).toEqual(node.key)
    const hashes = await store.getChunkHashes(scope.userId, state.contentId)
    expect(Array.from(hashes.keys())).toEqual([1])
    expect(hex(hashes.get(1))).toBe(hex(hash))
    expect(api.pendingChunks(upload.layout, hashes, [0, 1])).toEqual([0, 2, 3])
    expect(api.pendingChunks(upload.layout, hashes, [])).toEqual([0, 1, 2, 3])

    expect(await api.resumeUpload(vault, scope, state, { ...source, modified: 1 })).toBeNull()
    expect(await api.resumeUpload(vault, { ...scope, vaultVersion: 4 }, state, source)).toBeNull()
    expect(await api.resumeUpload(api.generateVaultKey(), scope, state, source)).toBeNull()

    await store.deleteUpload(scope.userId, state.contentId)
    expect(await store.listUploads(scope.userId)).toEqual([])
    expect((await store.getChunkHashes(scope.userId, state.contentId)).size).toBe(0)
    await expect(store.saveChunkHash(scope.userId, state.contentId, 0, hash)).rejects.toThrow(
      'Unknown upload',
    )
  })

  it('recognizes the plaintext of uploaded chunks without storing a readable hash', async () => {
    const store = await api.KeyStore.open()
    const scope = { userId: api.newId(), vaultVersion: 1 }
    const node = { id: api.newId(), key: api.generateNodeKey() }
    const { state } = await api.prepareUpload(api.generateVaultKey(), scope, node, { size: 3, modified: 1 }, 65536)
    const replaced = { id: api.newId(), parentId: null, contentId: api.newId() }
    await store.saveUpload({ ...state, replaced })
    expect((await store.listUploads(scope.userId))[0]?.replaced).toEqual(replaced)

    const plaintext = new Uint8Array([1, 2, 3])
    const hash = await api.sha256(plaintext)
    const sealed = await api.sealPlaintextHash(node.key, state.contentId, 0, plaintext)
    await store.saveChunkHash(scope.userId, state.contentId, 0, new Uint8Array(32), sealed)
    const known = (await store.getPlaintextHashes(scope.userId, state.contentId)).get(0)
    if (!known) throw new Error('Hash was not stored')
    expect(hex(known)).not.toContain(hex(hash))
    const matches = (index: number, data: api.Bytes) =>
      api.matchesPlaintextHash(node.key, state.contentId, index, known, data)
    expect(await matches(0, plaintext)).toBe(true)
    expect(await matches(0, new Uint8Array([1, 2, 4]))).toBe(false)
    expect(await matches(1, plaintext)).toBe(false)
  })

  it('forgets one user without touching another', async () => {
    const store = await api.KeyStore.open()
    const users = [api.newId(), api.newId()] as const
    const device = await newDevice()
    for (const userId of users) await store.pinAccountKey(userId, device.keyPair.publicKey)
    await store.forgetUser(users[0])
    expect(await store.getPinnedAccountKey(users[0])).toBeNull()
    expect(await store.getPinnedAccountKey(users[1])).not.toBeNull()
  })
})
