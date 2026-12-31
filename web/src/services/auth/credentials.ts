import { api, ApiError, type RequestOptions } from '@/services/api/client'
import type {
  ChangePasswordRequest,
  NodeKeyEnvelope,
  ReplaceRecoveryRequest,
  RotateVaultRequest,
  SafeHeaderEnvelope,
  SafeReplacement,
  Session,
  SessionVault,
  VaultKeysResponse,
} from '@/services/api/types'
import {
  createPasswordKeys,
  CryptoError,
  DecryptionError,
  derivePasswordKeys,
  deriveRecoveryKeys,
  equalBytes,
  formatRecoveryKey,
  fromBase64Url,
  generateRecoveryKey,
  generateVaultKey,
  isVaultPassword,
  openVaultKeyForDevice,
  resealAccountKey,
  resealNodeKey,
  resealSafeHeader,
  resealShareKeyForOwner,
  sealVaultKeyForDevice,
  sealVaultKeyWithPassword,
  sealVaultKeyWithRecovery,
  sha256,
  type StoredDevice,
  toBase64Url,
  type VaultKey,
} from '@/services/crypto'
import { getVault, peekVault, setVault, type Vault } from '@/services/vault/session'
import { ChangeNotAppliedError, NoDeviceKeyError, NotSentError, VaultChangedError, WrongPasswordError } from './errors'
import { withKeyStore } from './keyStore'
import { sealCredentials } from './registration'

type Progress = (done: number, total: number) => void

const isCode = (error: unknown, code: ApiError['code']) => error instanceof ApiError && error.code === code

async function loadOwnSession(): Promise<Session & { vault: SessionVault }> {
  const session = await api.get<Session>('/session')
  if (session.user.id !== getVault().userId || !session.vault) throw new VaultChangedError()
  return { ...session, vault: session.vault }
}

/** Returns the auth key after proving the password locally, so a typo never reaches the server. */
export async function confirmPassword(password: string): Promise<string> {
  const { vault: sealed } = await loadOwnSession()
  const { userId, vaultKey, vaultVersion } = getVault()
  if (sealed.version !== vaultVersion) throw new VaultChangedError()
  const { authKey, wrapKey } = await derivePasswordKeys(password, sealed.kdf)
  if (!(await isVaultPassword(wrapKey, vaultKey, fromBase64Url(sealed.password_check), { userId, vaultVersion }))) {
    throw new WrongPasswordError()
  }
  return toBase64Url(authKey)
}

export async function postCredentials(path: string, body: unknown, options?: RequestOptions): Promise<void> {
  try {
    await api.post(path, body, options)
  } catch (error) {
    if (isCode(error, 'forbidden')) throw new WrongPasswordError()
    throw error
  }
}

async function postVersioned(path: string, body: unknown): Promise<void> {
  try {
    await postCredentials(path, body)
  } catch (error) {
    if (isCode(error, 'conflict')) throw new VaultChangedError()
    throw error
  }
}

interface PreparedPasswordChange {
  recoveryKey?: undefined
  body: ChangePasswordRequest
}

export async function preparePasswordChange(current: string, next: string): Promise<PreparedPasswordChange> {
  const currentAuthKey = await confirmPassword(current)
  const { userId, vaultKey, vaultVersion } = getVault()
  const { kdf, authKey, wrapKey } = await createPasswordKeys(next)
  const envelope = await sealVaultKeyWithPassword(wrapKey, vaultKey, { userId, vaultVersion })
  return {
    body: {
      current_auth_key: currentAuthKey,
      vault_version: vaultVersion,
      kdf,
      auth_key: toBase64Url(authKey),
      vault_password_envelope: toBase64Url(envelope),
    },
  }
}

export const sendPasswordChange = ({ body }: PreparedPasswordChange) => postVersioned('/account/password', body)

/** After a lost answer: the stored salt shows whether the change was applied. */
export async function resolvePasswordChange(prepared: PreparedPasswordChange): Promise<void> {
  const session = await loadOwnSession()
  if (session.vault.kdf.salt !== prepared.body.kdf.salt) await sendPasswordChange(prepared)
}

interface PreparedRecoveryKey {
  recoveryKey: string
  body: ReplaceRecoveryRequest
}

export async function prepareRecoveryKey(password: string): Promise<PreparedRecoveryKey> {
  const currentAuthKey = await confirmPassword(password)
  const { userId, vaultKey, vaultVersion } = getVault()
  const recoveryKey = generateRecoveryKey()
  const { auth, wrapKey } = await deriveRecoveryKeys(recoveryKey)
  const envelope = await sealVaultKeyWithRecovery(wrapKey, vaultKey, { userId, vaultVersion })
  return {
    recoveryKey: formatRecoveryKey(recoveryKey),
    body: {
      current_auth_key: currentAuthKey,
      vault_version: vaultVersion,
      vault_recovery_envelope: toBase64Url(envelope),
      recovery_auth: toBase64Url(auth),
    },
  }
}

/** Sending the same body twice has no further effect, so this is also the retry. */
export const sendRecoveryKey = ({ body }: PreparedRecoveryKey) => postVersioned('/account/recovery', body)

/** After a lost answer: a newer vault has another recovery key, so this one is not in effect. */
export async function resolveRecoveryKey(prepared: PreparedRecoveryKey): Promise<void> {
  const session = await loadOwnSession()
  if (session.vault.version > prepared.body.vault_version) throw new ChangeNotAppliedError()
  await sendRecoveryKey(prepared)
}

interface PreparedRotation {
  recoveryKey: string
  vault: Vault
  fromVersion: number
  currentAuthKey: string
  device: StoredDevice
  deviceEnvelope: string
  accountEnvelope: string
  credentials: Awaited<ReturnType<typeof sealCredentials>>['fields']
}

export async function prepareRotation(password: string): Promise<PreparedRotation> {
  const old = getVault()
  const { userId, vaultVersion: fromVersion } = old
  const currentAuthKey = await confirmPassword(password)
  const session = await loadOwnSession()
  const deviceId = session.device?.id
  const device = deviceId ? await withKeyStore((store) => store.findDevice(userId, deviceId)) : null
  if (!device) throw new NoDeviceKeyError()

  const vault: Vault = { ...old, vaultKey: generateVaultKey(), vaultVersion: fromVersion + 1 }
  const scope = { userId, vaultVersion: vault.vaultVersion }
  const { recoveryKey, fields } = await sealCredentials(password, vault.vaultKey, scope)
  const [deviceEnvelope, accountEnvelope] = await Promise.all([
    sealVaultKeyForDevice(old.accountKeyPair, device.keyPair.publicKey, vault.vaultKey, {
      ...scope,
      deviceId: device.deviceId,
    }),
    resealAccountKey(old.vaultKey, vault.vaultKey, fromBase64Url(session.vault.account_private_envelope), userId, old.accountPublicKey),
  ])
  return {
    recoveryKey,
    vault,
    fromVersion,
    currentAuthKey,
    device,
    deviceEnvelope: toBase64Url(deviceEnvelope),
    accountEnvelope: toBase64Url(accountEnvelope),
    credentials: fields,
  }
}

const RESEAL_BATCH = 64

type Reseal = typeof resealNodeKey | typeof resealShareKeyForOwner

/** Keeps an envelope that the old key cannot open, because one damaged item must not block the rotation. */
async function resealOrKeep(reseal: Reseal, from: VaultKey, to: VaultKey, envelope: string, userId: string, id: string): Promise<string> {
  try {
    return toBase64Url(await reseal(from, to, fromBase64Url(envelope), userId, id))
  } catch (error) {
    if (error instanceof DecryptionError) return envelope
    throw error
  }
}

async function resealKeys(
  reseal: Reseal,
  keys: NodeKeyEnvelope[],
  from: VaultKey,
  to: VaultKey,
  userId: string,
  onProgress: Progress = () => undefined,
): Promise<NodeKeyEnvelope[]> {
  const resealed: NodeKeyEnvelope[] = []
  for (let start = 0; start < keys.length; start += RESEAL_BATCH) {
    const batch = keys.slice(start, start + RESEAL_BATCH).map(async ({ id, key_envelope }) => ({
      id,
      key_envelope: await resealOrKeep(reseal, from, to, key_envelope, userId, id),
    }))
    resealed.push(...(await Promise.all(batch)))
    onProgress(resealed.length, keys.length)
  }
  return resealed
}

/** Keeps a damaged header for the same reason as resealOrKeep. */
const resealSafes = (safes: SafeHeaderEnvelope[], from: VaultKey, to: VaultKey, userId: string): Promise<SafeReplacement[]> =>
  Promise.all(
    safes.map(async ({ id, header }) => {
      const envelope = fromBase64Url(header)
      const previous_sha256 = toBase64Url(await sha256(envelope))
      try {
        return { id, previous_sha256, header: toBase64Url(await resealSafeHeader(from, to, envelope, { userId, safeId: id })) }
      } catch (error) {
        if (error instanceof DecryptionError) return { id, previous_sha256, header }
        throw error
      }
    }),
  )

const ROTATION_ATTEMPTS = 3
// Both requests carry one entry per file.
const ROTATION_TIMEOUT = 10 * 60_000

/** Does nothing when the user signed out or changed the account in the meantime. */
async function adoptVault(vault: Vault, fromVersion: number): Promise<void> {
  // The rotation is already in effect, so a failing key store must not report it as failed.
  await withKeyStore((store) => store.pinVault(vault.userId, vault.vaultVersion, vault.vaultKey)).catch(() => undefined)
  const current = peekVault()
  if (current?.userId === vault.userId && current.vaultVersion === fromVersion) setVault(vault)
}

export async function sendRotation(prepared: PreparedRotation, onProgress: Progress = () => undefined): Promise<void> {
  const { vault, fromVersion } = prepared
  const old = getVault()
  for (let attempt = 1; ; attempt++) {
    const keys = await api.get<VaultKeysResponse>('/vault/keys', { timeout: ROTATION_TIMEOUT })
    if (keys.version !== fromVersion || old.vaultVersion !== fromVersion) throw new VaultChangedError()
    let nodes: NodeKeyEnvelope[]
    let shares: NodeKeyEnvelope[]
    let safes: SafeReplacement[]
    try {
      safes = await resealSafes(keys.safes, old.vaultKey, vault.vaultKey, vault.userId)
      shares = await resealKeys(resealShareKeyForOwner, keys.shares, old.vaultKey, vault.vaultKey, vault.userId)
      nodes = await resealKeys(resealNodeKey, keys.nodes, old.vaultKey, vault.vaultKey, vault.userId, onProgress)
    } catch (error) {
      if (error instanceof CryptoError) throw new NotSentError(error)
      throw error
    }
    try {
      await postCredentials('/vault/rotate', {
        ...prepared.credentials,
        current_auth_key: prepared.currentAuthKey,
        from_version: fromVersion,
        device_envelope: prepared.deviceEnvelope,
        account_private_envelope: prepared.accountEnvelope,
        safes,
        // Must stay last and in this order: the server checks everything else before it reads the long lists.
        shares,
        nodes,
      } satisfies RotateVaultRequest, { timeout: ROTATION_TIMEOUT })
      break
    } catch (error) {
      // A file, a share or a vault changed meanwhile, so everything is read again.
      if (!isCode(error, 'conflict') || attempt === ROTATION_ATTEMPTS) throw error
    }
  }
  await adoptVault(vault, fromVersion)
}

/** After a lost answer: finds out whether this rotation was applied, and repeats it if not. */
export async function resolveRotation(prepared: PreparedRotation, onProgress?: Progress): Promise<void> {
  const { vault, fromVersion, device } = prepared
  const session = await loadOwnSession()
  if (session.vault.version === fromVersion) return sendRotation(prepared, onProgress)
  if (session.vault.version > vault.vaultVersion) throw new ChangeNotAppliedError()
  if (session.vault.version !== vault.vaultVersion) throw new VaultChangedError()
  const applied = await openVaultKeyForDevice(
    device.keyPair,
    vault.accountPublicKey,
    fromBase64Url(session.vault.device_envelope),
    { userId: vault.userId, vaultVersion: vault.vaultVersion, deviceId: device.deviceId },
  )
  if (!equalBytes(applied, vault.vaultKey)) throw new ChangeNotAppliedError()
  await adoptVault(vault, fromVersion)
}
