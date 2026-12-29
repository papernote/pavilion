import { api, ApiError, setCsrfToken } from '@/services/api/client'
import type { LoginRequest, NewDevice, PreloginResponse, RegisterRequest, Session } from '@/services/api/types'
import {
  type AccountKeyPair,
  createAccountKey,
  createPasswordKeys,
  derivePasswordKeys,
  DecryptionError,
  deriveRecoveryKeys,
  formatRecoveryKey,
  fromBase64Url,
  generateDeviceKeyPair,
  generateRecoveryKey,
  generateVaultKey,
  newId,
  openVaultKeyWithPassword,
  sealVaultKeyForDevice,
  sealVaultKeyWithPassword,
  sealVaultKeyWithRecovery,
  type StoredDevice,
  toBase64Url,
  type VaultKey,
  type VaultScope,
} from '@/services/crypto'
import { describeUserAgent } from '@/utils/userAgent'
import { WrongAccountError, WrongPasswordError } from './errors'
import { withKeyStore } from './keyStore'
import { requestPersistentStorage } from './persistence'

export const defaultDeviceName = () => describeUserAgent(navigator.userAgent)

export const isRejectedCredential = (error: unknown) => error instanceof ApiError && error.code === 'unauthorized'

export interface SignIn {
  session: Session
  /** Opens the vault and registers this browser without asking twice. */
  password: { wrapKey: CryptoKey; authKey: string }
}

export const login = (request: LoginRequest) =>
  api.post<Session>('/auth/login', request, { credentialCheck: true })

/** The server already replaced the session cookie, so the next attempt needs the new token. */
export function refuse(session: Session): never {
  setCsrfToken(session.csrf_token)
  throw new WrongAccountError()
}

/** Only the account of this password has an envelope that the derived key opens. */
async function checkOwnVault(session: Session, wrapKey: CryptoKey): Promise<void> {
  const { user, vault } = session
  if (!vault) refuse(session)
  const scope = { userId: user.id, vaultVersion: vault.version }
  try {
    const vaultKey = await openVaultKeyWithPassword(wrapKey, fromBase64Url(vault.password_envelope), scope)
    vaultKey.fill(0)
  } catch (error) {
    if (error instanceof DecryptionError) refuse(session)
    throw error
  }
}

/** Accepts the session of a prepared account only. */
export async function openedFor(userId: string, username: string, session: Session): Promise<Session> {
  if (session.user.id !== userId || session.user.username !== username) refuse(session)
  await withKeyStore((store) => store.nameAccount(userId, username, true))
  requestPersistentStorage()
  return session
}

async function derivePassword(username: string, password: string): Promise<SignIn['password']> {
  const { kdf } = await api.post<PreloginResponse>('/auth/prelogin', { username })
  const { authKey, wrapKey } = await derivePasswordKeys(password, kdf)
  return { wrapKey, authKey: toBase64Url(authKey) }
}

/** Fails with totp_required when the account needs a code that was not given. */
export async function signInWithPassword(username: string, password: string, totpCode?: string): Promise<SignIn> {
  const keys = await derivePassword(username, password)
  const session = await login({ username, auth_key: keys.authKey, ...(totpCode && { totp_code: totpCode }) })
  if (session.user.username !== username) refuse(session)
  await checkOwnVault(session, keys.wrapKey)
  return { session, password: keys }
}

/** Fetches the sealed vault for an open session that has no usable device key. */
export async function provePassword(username: string, password: string): Promise<SignIn> {
  const keys = await derivePassword(username, password)
  try {
    return { session: await api.post<Session>('/vault/unlock', { current_auth_key: keys.authKey }), password: keys }
  } catch (error) {
    if (error instanceof ApiError && error.code === 'forbidden') throw new WrongPasswordError()
    throw error
  }
}

export async function newDeviceFor(
  device: StoredDevice,
  account: AccountKeyPair,
  vaultKey: VaultKey,
  scope: VaultScope,
): Promise<NewDevice> {
  const { deviceId, keyPair } = device
  return {
    id: deviceId,
    name: defaultDeviceName(),
    public_key: toBase64Url(keyPair.publicKey),
    envelope: toBase64Url(await sealVaultKeyForDevice(account, keyPair.publicKey, vaultKey, { ...scope, deviceId })),
  }
}

/** Seals the vault key under the password and under a new recovery key. */
export async function sealCredentials(password: string, vaultKey: VaultKey, scope: VaultScope) {
  const recoveryKey = generateRecoveryKey()
  const [passwordKeys, recoveryKeys] = await Promise.all([createPasswordKeys(password), deriveRecoveryKeys(recoveryKey)])
  const { kdf, authKey, wrapKey } = passwordKeys
  return {
    recoveryKey: formatRecoveryKey(recoveryKey),
    fields: {
      kdf,
      auth_key: toBase64Url(authKey),
      vault_password_envelope: toBase64Url(await sealVaultKeyWithPassword(wrapKey, vaultKey, scope)),
      vault_recovery_envelope: toBase64Url(await sealVaultKeyWithRecovery(recoveryKeys.wrapKey, vaultKey, scope)),
      recovery_auth: toBase64Url(recoveryKeys.auth),
    },
  }
}

export interface Identity {
  username: string
  setup_token?: string
  invite?: string
}

export interface PreparedRegistration {
  recoveryKey: string
  body: Omit<RegisterRequest, keyof Identity>
}

/** Creates all keys and stores the device key; nothing is sent before the recovery key is confirmed. */
export async function prepareRegistration(password: string): Promise<PreparedRegistration> {
  const scope = { userId: newId(), vaultVersion: 1 }
  const vaultKey = generateVaultKey()
  const { recoveryKey, fields } = await sealCredentials(password, vaultKey, scope)
  const { account, envelope } = await createAccountKey(vaultKey, scope.userId)
  const device: StoredDevice = { deviceId: newId(), keyPair: await generateDeviceKeyPair() }
  const newDevice = await newDeviceFor(device, account, vaultKey, scope)
  vaultKey.fill(0)
  await withKeyStore(async (store) => {
    await store.saveCandidateDevice(scope.userId, device)
    await store.activateDevice(scope.userId, device.deviceId)
    await store.pinAccountKey(scope.userId, account.publicKey)
  })
  return {
    recoveryKey,
    body: {
      ...fields,
      user_id: scope.userId,
      account_public_key: toBase64Url(account.publicKey),
      account_private_envelope: toBase64Url(envelope),
      device: newDevice,
    },
  }
}

/** The server answers an exact repetition with a new session, so this is also the retry after a lost answer. */
export async function register({ body }: PreparedRegistration, identity: Identity): Promise<Session> {
  const request: RegisterRequest = { ...body, ...identity }
  return openedFor(body.user_id, identity.username, await api.post<Session>('/auth/register', request, { credentialCheck: true }))
}
