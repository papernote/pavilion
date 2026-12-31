import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { NodeKeyEnvelope, RotateVaultRequest, Session } from '@/services/api/types'
import { api, setCsrfToken } from '@/services/api/client'
import {
  confirmPassword,
  prepareRecoveryKey,
  prepareRotation,
  preparePasswordChange,
  resolvePasswordChange,
  resolveRotation,
  sendPasswordChange,
  sendRecoveryKey,
  sendRotation,
} from '@/services/auth/credentials'
import { VaultChangedError, WrongPasswordError } from '@/services/auth/errors'
import { finishRecovery, prepareRecovery, resolveRecovery, startRecovery } from '@/services/auth/recovery'
import { prepareRegistration, register, signInWithPassword } from '@/services/auth/registration'
import { disableTotp, enableTotp, newTotpSecret } from '@/services/auth/totp'
import {
  equalBytes,
  fromBase64Url,
  generateDeviceKeyPair,
  generateNodeKey,
  generateShareKey,
  generateVaultKey,
  type NodeKey,
  newId,
  openNodeKey,
  openSafeHeader,
  openShareKeyForOwner,
  sealNodeKey,
  sealSafeHeader,
  sealShareKeyForOwner,
  sha256,
  toBase64Url,
} from '@/services/crypto'
import { fromBase32 } from '@/services/crypto/bytes'
import { getVault, peekVault } from '@/services/vault/session'
import { FakeServer, TOTP_CODE } from '@/test/fakeServer'
import type { SessionController } from './sessionController'

const PASSWORD = 'correct horse battery'
let server: FakeServer

beforeEach(() => {
  server = new FakeServer().install()
})

const status = (controller: SessionController) => controller.getState().status

async function signUp() {
  const controller = await server.open()
  const prepared = await prepareRegistration(PASSWORD)
  await controller.openSession(await register(prepared, { username: 'ada' }))
  return { controller, recoveryKey: prepared.recoveryKey, userId: prepared.body.user_id }
}

async function signIn(controller: SessionController, password = PASSWORD, code?: string) {
  const result = await signInWithPassword('ada', password, code)
  await controller.openSession(result.session, result.password)
}

async function addBrowser() {
  const browser = server.newBrowser()
  const controller = await server.open(browser)
  await signIn(controller)
  return { browser, controller }
}

async function addNode(): Promise<{ id: string; key: NodeKey }> {
  const { vaultKey, userId } = getVault()
  const node = { id: newId(), key: generateNodeKey() }
  const envelope = toBase64Url(await sealNodeKey(vaultKey, node.key, userId, node.id))
  server.nodes.set(node.id, { id: node.id, key_envelope: envelope })
  return node
}

describe('session', () => {
  it('reports a new server, signs up, reloads unlocked and signs out', async () => {
    const first = await server.open()
    expect(first.getState()).toMatchObject({ status: 'unauthenticated', server: { initialized: false } })
    const { userId } = await signUp()
    const { vaultKey } = getVault()
    const reloaded = await server.open()
    expect(status(reloaded)).toBe('authenticated')
    expect(getVault()).toMatchObject({ userId, vaultVersion: 1 })
    expect(equalBytes(getVault().vaultKey, vaultKey)).toBe(true)
    await reloaded.signOut()
    expect(reloaded.getState()).toMatchObject({ status: 'unauthenticated', ended: false })
    expect(peekVault()).toBeNull()
  })

  it('ends the session that another tab renewed without telling this one', async () => {
    const { controller } = await signUp()
    setCsrfToken('outdated')
    await controller.signOut()
    expect(server.sessions.size).toBe(0)
    await controller.refresh()
    expect(status(controller)).toBe('unauthenticated')
  })

  it('clears the vault in the same tick when the session ends', async () => {
    const { controller } = await signUp()
    server.sessions.clear()
    const seen: boolean[] = []
    controller.subscribe(() => seen.push(controller.getState().status === 'unauthenticated' && peekVault() === null))
    await controller.refresh()
    expect(controller.getState()).toMatchObject({ ended: true })
    expect(seen.length).toBeGreaterThan(0)
    expect(seen).not.toContain(false)
  })

  it('reports an unreachable server at start and recovers', async () => {
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('offline')))
    const { SessionController: Controller } = await import('./sessionController')
    const controller = new Controller()
    await expect(controller.refresh()).rejects.toThrow()
    expect(status(controller)).toBe('error')
    server.install()
    await controller.refresh()
    expect(status(controller)).toBe('unauthenticated')
  })

  it('asks for the password once after the browser lost its device key', async () => {
    await signUp()
    const [old] = server.devices.keys()
    server.currentBrowser().database.stores.forEach((store) => (store.rows = []))
    const controller = await server.open()
    expect(controller.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    await expect(controller.unlockWithPassword('wrong password!')).rejects.toThrow(WrongPasswordError)
    expect(peekVault()).toBeNull()
    await controller.unlockWithPassword(PASSWORD)
    expect(status(controller)).toBe('authenticated')
    expect(server.devices.size).toBe(1)
    expect(server.devices.has(old ?? '')).toBe(false)
    expect(status(await server.open())).toBe('authenticated')
  })

  it('refuses a changed account key', async () => {
    const { userId } = await signUp()
    const account = server.users.get(userId)
    if (!account) throw new Error('Missing user')
    account.register.account_public_key = toBase64Url((await generateDeviceKeyPair()).publicKey)
    const controller = await server.open()
    expect(controller.getState()).toMatchObject({ status: 'locked', reason: 'key-changed' })
    expect(peekVault()).toBeNull()
  })

  it('keeps an account whose registration answer was lost', async () => {
    const controller = await server.open()
    const prepared = await prepareRegistration(PASSWORD)
    server.loseAnswerTo = '/auth/register'
    await expect(register(prepared, { username: 'ada' })).rejects.toMatchObject({ code: 'network' })
    await controller.openSession(await register(prepared, { username: 'ada' }))
    expect(status(controller)).toBe('authenticated')
    expect(server.users.size).toBe(1)
  })
})

describe('a new browser', () => {
  it('opens with the password alone and stays registered', async () => {
    const { userId } = await signUp()
    const { vaultKey } = getVault()
    const phone = await addBrowser()
    expect(status(phone.controller)).toBe('authenticated')
    expect(getVault().userId).toBe(userId)
    expect(equalBytes(getVault().vaultKey, vaultKey)).toBe(true)
    expect(server.devices.size).toBe(2)
    expect(status(await server.open(phone.browser))).toBe('authenticated')
    await signIn(await server.open(phone.browser))
    expect(server.devices.size).toBe(2)
  })

  it('asks for the password after a sign-in that did not prove it', async () => {
    const { userId } = await signUp()
    const { browser, controller } = await addBrowser()
    await controller.signOut()
    server.devices.delete(browser.devices.get(userId) ?? '')
    const { session } = await signInWithPassword('ada', PASSWORD)
    await controller.openSession({ ...session, vault: null })
    expect(controller.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    expect(peekVault()).toBeNull()
    await controller.unlockWithPassword(PASSWORD)
    expect(status(controller)).toBe('authenticated')
    expect(status(await server.open(browser))).toBe('authenticated')
  })

  it('registers again after a lost answer', async () => {
    await signUp()
    const browser = server.newBrowser()
    const controller = await server.open(browser)
    server.loseAnswerTo = '/devices'
    await expect(signIn(controller)).rejects.toMatchObject({ code: 'network' })
    await signIn(controller)
    expect(status(controller)).toBe('authenticated')
    expect(status(await server.open(browser))).toBe('authenticated')
  })

  it('loses access when another device removes it', async () => {
    const { userId } = await signUp()
    const laptop = server.currentBrowser()
    const phone = await addBrowser()
    await server.open(laptop)
    const id = phone.browser.devices.get(userId) ?? ''
    await api.delete(`/devices/${id}`)
    expect((await server.open(phone.browser)).getState()).toMatchObject({ status: 'unauthenticated' })
  })
})

describe('two-factor sign-in', () => {
  it('needs a code with the password until it is turned off', async () => {
    const { controller } = await signUp()
    const secret = newTotpSecret('ada')
    await expect(enableTotp('not my password', secret, TOTP_CODE)).rejects.toThrow(WrongPasswordError)
    await expect(enableTotp(PASSWORD, secret, '000000')).rejects.toMatchObject({ code: 'totp_invalid' })
    await enableTotp(PASSWORD, secret, TOTP_CODE)
    expect(server.sent('/account/totp/enable')).toMatchObject({ secret: toBase64Url(secret.bytes), code: TOTP_CODE })

    await controller.signOut()
    await expect(signIn(controller)).rejects.toMatchObject({ code: 'totp_required' })
    await expect(signIn(controller, PASSWORD, '000000')).rejects.toMatchObject({ code: 'totp_invalid' })
    expect(peekVault()).toBeNull()
    await signIn(controller, PASSWORD, TOTP_CODE)
    expect(status(controller)).toBe('authenticated')

    await disableTotp(PASSWORD)
    await controller.signOut()
    await signIn(controller)
    expect(status(controller)).toBe('authenticated')
  })

  it('is turned off by an account recovery', async () => {
    const { recoveryKey } = await signUp()
    await enableTotp(PASSWORD, newTotpSecret('ada'), TOTP_CODE)
    const controller = await server.open(server.newBrowser())
    const started = await startRecovery('ada', recoveryKey)
    await controller.openSession(await finishRecovery(started, await prepareRecovery(started, 'another long password')))
    await controller.signOut()
    await signIn(controller, 'another long password')
    expect(status(controller)).toBe('authenticated')
  })

  it('hands the secret to authenticator apps in their format', () => {
    const { bytes, text, uri } = newTotpSecret('ada')
    expect(bytes).toHaveLength(20)
    expect(text).toMatch(/^[A-Z2-7]{32}$/)
    expect(fromBase32(text)).toEqual(bytes)
    const parsed = new URL(uri)
    expect(decodeURIComponent(parsed.pathname)).toMatch(/Pavilion:ada@/)
    expect(Object.fromEntries(parsed.searchParams)).toEqual({ secret: text, issuer: 'Pavilion' })
  })
})

describe('account recovery', () => {
  it('sets a new password, recovery key and device', async () => {
    const { recoveryKey } = await signUp()
    const { vaultKey } = getVault()
    const controller = await server.open(server.newBrowser())
    await expect(startRecovery('ada', 'A'.repeat(32))).rejects.toMatchObject({ code: 'unauthorized' })
    const started = await startRecovery('ada', recoveryKey)
    const prepared = await prepareRecovery(started, 'another long password')
    expect(prepared.recoveryKey).not.toBe(recoveryKey)
    await controller.openSession(await finishRecovery(started, prepared))
    expect(status(controller)).toBe('authenticated')
    expect(equalBytes(getVault().vaultKey, vaultKey)).toBe(true)
    expect(server.devices.size).toBe(1)
    await controller.signOut()
    await expect(signIn(controller)).rejects.toMatchObject({ code: 'unauthorized' })
    await signIn(controller, 'another long password')
    expect(status(controller)).toBe('authenticated')
  })

  it('renews an expired token and finishes after a lost answer', async () => {
    const { recoveryKey } = await signUp()
    const controller = await server.open(server.newBrowser())
    const started = await startRecovery('ada', recoveryKey)
    const prepared = await prepareRecovery(started, 'another long password')
    server.loseAnswerTo = '/auth/recovery/finish'
    await expect(finishRecovery({ ...started, token: 'expired' }, prepared)).rejects.toMatchObject({ code: 'network' })
    await controller.openSession(await resolveRecovery(started, prepared))
    expect(status(controller)).toBe('authenticated')
  })
})

describe('password and recovery key', () => {
  it('checks a password without the envelope and without sending anything', async () => {
    await signUp()
    const { vault } = await api.get<Session>('/session')
    expect(vault).toMatchObject({ password_envelope: '', password_check: expect.stringMatching(/^.{62}$/) as string })
    const before = server.requests.length
    await confirmPassword(PASSWORD)
    await expect(confirmPassword('password of a vault')).rejects.toThrow(WrongPasswordError)
    expect(server.requests.slice(before).map(({ method, path }) => `${method} ${path}`)).toEqual(['GET /session', 'GET /session'])

    await sendPasswordChange(await preparePasswordChange(PASSWORD, 'another long password'))
    await expect(confirmPassword(PASSWORD)).rejects.toThrow(WrongPasswordError)
    await sendRotation(await prepareRotation('another long password'))
    await confirmPassword('another long password')
  })

  it('changes the password without touching the vault key', async () => {
    const { controller } = await signUp()
    const { vaultKey } = getVault()
    await expect(preparePasswordChange('not my password', 'another long password')).rejects.toThrow(WrongPasswordError)
    expect(server.sent('/account/password')).toBeUndefined()
    await sendPasswordChange(await preparePasswordChange(PASSWORD, 'another long password'))
    await controller.signOut()
    await signIn(controller, 'another long password')
    expect(equalBytes(getVault().vaultKey, vaultKey)).toBe(true)
  })

  it('does not send a password change twice when only the answer was lost', async () => {
    await signUp()
    const change = await preparePasswordChange(PASSWORD, 'another long password')
    server.loseAnswerTo = '/account/password'
    await expect(sendPasswordChange(change)).rejects.toMatchObject({ code: 'network' })
    await resolvePasswordChange(change)
    expect(server.requests.filter(({ path }) => path === '/account/password')).toHaveLength(1)
  })

  it('replaces the recovery key', async () => {
    const { recoveryKey } = await signUp()
    const prepared = await prepareRecoveryKey(PASSWORD)
    await sendRecoveryKey(prepared)
    await server.open(server.newBrowser())
    await expect(startRecovery('ada', recoveryKey)).rejects.toMatchObject({ code: 'unauthorized' })
    await expect(startRecovery('ada', prepared.recoveryKey)).resolves.toBeDefined()
  })

  it('reports a vault that changed elsewhere', async () => {
    const { userId } = await signUp()
    const change = await preparePasswordChange(PASSWORD, 'another long password')
    const account = server.users.get(userId)
    if (account) account.version = 2
    await expect(sendPasswordChange(change)).rejects.toThrow(VaultChangedError)
  })
})

describe('vault rotation', () => {
  const openAll = async (nodes: { id: string; key: NodeKey }[], envelopes: NodeKeyEnvelope[]) => {
    const { vaultKey, userId } = getVault()
    expect(envelopes.map(({ id }) => id).sort()).toEqual(nodes.map(({ id }) => id).sort())
    for (const { id, key } of nodes) {
      const envelope = envelopes.find((entry) => entry.id === id)?.key_envelope ?? ''
      expect(equalBytes(await openNodeKey(vaultKey, fromBase64Url(envelope), userId, id), key)).toBe(true)
    }
  }

  it('seals everything again, even when files change meanwhile', async () => {
    await signUp()
    const old = getVault()
    const laptop = server.currentBrowser()
    const phone = await addBrowser()
    await server.open(laptop)

    const nodes = [await addNode(), await addNode()]
    const prepared = await prepareRotation(PASSWORD)
    const late = await addNode()
    const lateEnvelope = server.nodes.get(late.id)
    server.nodes.delete(late.id)
    server.before = { path: '/vault/rotate', run: () => lateEnvelope && server.nodes.set(late.id, lateEnvelope) }
    await sendRotation(prepared)

    const payload = server.sent('/vault/rotate') as RotateVaultRequest
    expect(payload.from_version).toBe(1)
    expect(Object.keys(payload).at(-1)).toBe('nodes')
    expect(payload).not.toHaveProperty('recoveryKey')
    expect(getVault().vaultVersion).toBe(2)
    expect(equalBytes(getVault().vaultKey, old.vaultKey)).toBe(false)
    expect(getVault().accountPublicKey).toEqual(old.accountPublicKey)
    await openAll([...nodes, late], payload.nodes)

    expect(status(await server.open(laptop))).toBe('authenticated')
    await openAll([...nodes, late], Array.from(server.nodes.values()))

    expect(server.devices.size).toBe(1)
    const other = await server.open(phone.browser)
    expect(status(other)).toBe('unauthenticated')
    await signIn(other)
    expect(status(other)).toBe('authenticated')
    expect(getVault().vaultVersion).toBe(2)
  })

  it('seals the headers of password-protected vaults again, without their passwords', async () => {
    await signUp()
    const { userId, vaultKey } = getVault()
    const [safeId, damagedId] = [newId(), newId()]
    const kdf = { alg: 'argon2id', m: 131072, t: 3, p: 1, salt: toBase64Url(new Uint8Array(16)) } as const
    const header = { name: 'Private', kdf, keyEnvelope: new Uint8Array(62).fill(9) }
    const sealed = toBase64Url(await sealSafeHeader(vaultKey, header, { userId, safeId }))
    server.safes.set(safeId, { id: safeId, header: sealed })
    server.safes.set(damagedId, { id: damagedId, header: sealed })
    await sendRotation(await prepareRotation(PASSWORD))
    const moved = fromBase64Url(server.safes.get(safeId)?.header ?? '')
    expect(await openSafeHeader(getVault().vaultKey, moved, { userId, safeId })).toEqual(header)
    expect(server.safes.get(damagedId)?.header).toBe(sealed)
    // Lets the server refuse the rotation if another device changed a header meanwhile.
    const hash = toBase64Url(await sha256(fromBase64Url(sealed)))
    const { safes } = server.sent('/vault/rotate') as RotateVaultRequest
    expect(safes.map(({ previous_sha256 }) => previous_sha256)).toEqual([hash, hash])
  })

  it('seals the keys of shares that take new files again', async () => {
    await signUp()
    const { userId, vaultKey } = getVault()
    const [shareId, damagedId] = [newId(), newId()]
    const key = generateShareKey()
    const sealed = toBase64Url(await sealShareKeyForOwner(vaultKey, key, userId, shareId))
    server.shareKeys.set(shareId, { id: shareId, key_envelope: sealed })
    server.shareKeys.set(damagedId, { id: damagedId, key_envelope: sealed })
    await sendRotation(await prepareRotation(PASSWORD))
    const moved = fromBase64Url(server.shareKeys.get(shareId)?.key_envelope ?? '')
    expect(equalBytes(await openShareKeyForOwner(getVault().vaultKey, moved, userId, shareId), key)).toBe(true)
    expect(server.shareKeys.get(damagedId)?.key_envelope).toBe(sealed)
    expect(Object.keys(server.sent('/vault/rotate') as RotateVaultRequest).slice(-2)).toEqual(['shares', 'nodes'])
  })

  it('keeps the envelope of a damaged item as it is', async () => {
    await signUp()
    const node = await addNode()
    const { userId } = getVault()
    const damaged = newId()
    const envelope = toBase64Url(await sealNodeKey(generateVaultKey(), generateNodeKey(), userId, damaged))
    server.nodes.set(damaged, { id: damaged, key_envelope: envelope })
    await sendRotation(await prepareRotation(PASSWORD))
    expect(getVault().vaultVersion).toBe(2)
    expect(server.nodes.get(damaged)?.key_envelope).toBe(envelope)
    await openAll([node], Array.from(server.nodes.values()).filter(({ id }) => id !== damaged))
  })

  it('recognizes a rotation whose answer was lost', async () => {
    await signUp()
    const node = await addNode()
    const prepared = await prepareRotation(PASSWORD)
    server.loseAnswerTo = '/vault/rotate'
    await expect(sendRotation(prepared)).rejects.toMatchObject({ code: 'network' })
    expect(getVault().vaultVersion).toBe(1)
    await resolveRotation(prepared)
    expect(getVault().vaultVersion).toBe(2)
    await openAll([node], Array.from(server.nodes.values()))
    expect(server.requests.filter(({ path }) => path === '/vault/rotate')).toHaveLength(1)
  })

  it('asks for the password when this browser never learned that its rotation was applied', async () => {
    await signUp()
    server.loseAnswerTo = '/vault/rotate'
    await expect(sendRotation(await prepareRotation(PASSWORD))).rejects.toMatchObject({ code: 'network' })
    const reloaded = await server.open()
    expect(reloaded.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    await reloaded.unlockWithPassword(PASSWORD)
    expect(getVault().vaultVersion).toBe(2)
    expect(status(await server.open())).toBe('authenticated')
  })

  it('stops when another device rotated first', async () => {
    const { userId } = await signUp()
    const prepared = await prepareRotation(PASSWORD)
    const account = server.users.get(userId)
    if (account) account.version = 2
    await expect(sendRotation(prepared)).rejects.toThrow(VaultChangedError)
    expect(server.sent('/vault/rotate')).toBeUndefined()
  })
})
