import { api } from '@/services/api/client'
import type { RecoveryFinishRequest, RecoveryStartResponse, Session } from '@/services/api/types'
import {
  type AccountKeyPair,
  deriveRecoveryKeys,
  equalBytes,
  fromBase64Url,
  generateDeviceKeyPair,
  newId,
  openAccountKey,
  openVaultKeyWithRecovery,
  parseRecoveryKey,
  PinnedKeyMismatchError,
  type RecoveryKeys,
  type StoredDevice,
  toBase64Url,
  type VaultKey,
  type VaultScope,
} from '@/services/crypto'
import { AccountError, ChangeNotAppliedError, describeError, InvalidRecoveryKeyError, isNotApplied } from './errors'
import { withKeyStore } from './keyStore'
import { isRejectedCredential, login, newDeviceFor, openedFor, sealCredentials } from './registration'

async function readRecoveryKey(text: string): Promise<RecoveryKeys> {
  let key
  try {
    key = parseRecoveryKey(text)
  } catch {
    throw new InvalidRecoveryKeyError()
  }
  return deriveRecoveryKeys(key)
}

interface RecoveredKeys {
  vaultKey: VaultKey
  account: AccountKeyPair
}

/** The recovery key authenticates the vault key, which in turn authenticates the account key. */
async function openWithRecovery(
  wrapKey: CryptoKey,
  sealed: RecoveryStartResponse,
  scope: VaultScope,
): Promise<RecoveredKeys> {
  const vaultKey = await openVaultKeyWithRecovery(wrapKey, fromBase64Url(sealed.vault_recovery_envelope), scope)
  const pin = await withKeyStore(async (store) => {
    await store.checkVaultVersion(scope.userId, scope.vaultVersion)
    return store.getPinnedAccountKey(scope.userId)
  })
  const envelope = fromBase64Url(sealed.account_private_envelope)
  const account = await openAccountKey(vaultKey, envelope, scope.userId, pin)
  if (!equalBytes(account.publicKey, fromBase64Url(sealed.account_public_key))) {
    throw new PinnedKeyMismatchError('The server announced a different account key')
  }
  return { vaultKey, account }
}

export interface StartedRecovery extends RecoveredKeys {
  username: string
  recoveryAuth: string
  token: string
  scope: VaultScope
}

const requestRecovery = (username: string, recoveryAuth: string) =>
  api.post<RecoveryStartResponse>(
    '/auth/recovery/start',
    { username, recovery_auth: recoveryAuth },
    { credentialCheck: true },
  )

export async function startRecovery(username: string, recoveryKey: string): Promise<StartedRecovery> {
  const keys = await readRecoveryKey(recoveryKey)
  const recoveryAuth = toBase64Url(keys.auth)
  const started = await requestRecovery(username, recoveryAuth)
  const scope = { userId: started.user_id, vaultVersion: started.vault_version }
  const opened = await openWithRecovery(keys.wrapKey, started, scope)
  return { ...opened, username, recoveryAuth, token: started.recovery_token, scope }
}

export interface PreparedRecovery {
  recoveryKey: string
  body: Omit<RecoveryFinishRequest, 'recovery_token'>
}

export async function prepareRecovery(started: StartedRecovery, password: string): Promise<PreparedRecovery> {
  const { scope, username, vaultKey, account } = started
  const { recoveryKey, fields } = await sealCredentials(password, vaultKey, scope)
  const device: StoredDevice = { deviceId: newId(), keyPair: await generateDeviceKeyPair() }
  await withKeyStore(async (store) => {
    await store.pinAccountKey(scope.userId, account.publicKey)
    await store.pinVault(scope.userId, scope.vaultVersion, vaultKey)
    await store.nameAccount(scope.userId, username, true)
    await store.saveCandidateDevice(scope.userId, device)
  })
  const newDevice = await newDeviceFor(device, account, vaultKey, scope)
  return { recoveryKey, body: { ...fields, vault_version: scope.vaultVersion, device: newDevice } }
}

async function finish({ scope, username }: StartedRecovery, token: string, { body }: PreparedRecovery): Promise<Session> {
  const request: RecoveryFinishRequest = { recovery_token: token, ...body }
  return openedFor(scope.userId, username, await api.post<Session>('/auth/recovery/finish', request, { credentialCheck: true }))
}

/** Null when the new password is not in effect. */
async function signInRecovered({ scope, username }: StartedRecovery, { body }: PreparedRecovery): Promise<Session | null> {
  let session: Session
  try {
    session = await login({ username, auth_key: body.auth_key })
  } catch (error) {
    if (isRejectedCredential(error)) return null
    throw error
  }
  return openedFor(scope.userId, username, session)
}

export async function finishRecovery(started: StartedRecovery, prepared: PreparedRecovery): Promise<Session> {
  try {
    return await finishOrRenew(started, prepared)
  } catch (error) {
    if (!isNotApplied(error)) throw error
    let session: Session | null
    try {
      session = await signInRecovered(started, prepared)
    } catch (cause) {
      // An error of this check must not look like a rejection of the recovery itself.
      throw new AccountError(describeError(cause), { cause })
    }
    if (!session) throw error
    return session
  }
}

async function finishOrRenew(started: StartedRecovery, prepared: PreparedRecovery): Promise<Session> {
  try {
    return await finish(started, started.token, prepared)
  } catch (error) {
    if (!isRejectedCredential(error)) throw error
  }
  // The token lasts ten minutes, which saving the new recovery key can exceed.
  const again = await requestRecovery(started.username, started.recoveryAuth)
  if (again.vault_version !== started.scope.vaultVersion) throw new ChangeNotAppliedError()
  return finish(started, again.recovery_token, prepared)
}

/** After a lost answer: signs in when recovery was applied, otherwise sends it again. */
export async function resolveRecovery(started: StartedRecovery, prepared: PreparedRecovery): Promise<Session> {
  return (await signInRecovered(started, prepared)) ?? finishRecovery(started, prepared)
}
