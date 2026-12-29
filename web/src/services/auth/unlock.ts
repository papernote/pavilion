import type { Session, SessionVault } from '@/services/api/types'
import {
  AccountNameMismatchError,
  type Bytes,
  CryptoError,
  DecryptionError,
  derivePasswordKeys,
  equalBytes,
  fromBase64Url,
  openAccountKey,
  openVaultKeyForDevice,
  openVaultKeyWithPassword,
  PinnedKeyMismatchError,
  type StoredDevice,
  VaultRollbackError,
} from '@/services/crypto'
import type { Vault } from '@/services/vault/session'
import { registerThisDevice } from './devices'
import { WrongPasswordError } from './errors'
import { KeyStorageError, withKeyStore } from './keyStore'
import type { SignIn } from './registration'

export type LockReason =
  /** This browser has no usable device key yet, for example after a sign-in with a passkey. */
  | 'password'
  /** The server announced another account key than the pinned one. */
  | 'key-changed'
  /** The server sent an older vault than the last one opened here. */
  | 'rolled-back'
  /** The username and the user ID belong to different accounts known here. */
  | 'other-account'
  /** The envelopes could not be opened. */
  | 'damaged'
  /** The browser refuses to store keys. */
  | 'no-storage'

export type UnlockResult = { kind: 'unlocked'; vault: Vault } | { kind: 'locked'; reason: LockReason }

async function openSealedVault(
  session: Session,
  sealed: SessionVault,
  vaultKey: Vault['vaultKey'],
  accountPublicKey: Bytes,
): Promise<Vault> {
  const { id: userId, username } = session.user
  const envelope = fromBase64Url(sealed.account_private_envelope)
  const accountKeyPair = await openAccountKey(vaultKey, envelope, userId, accountPublicKey)
  await withKeyStore(async (store) => {
    await store.pinAccountKey(userId, accountPublicKey)
    await store.nameAccount(userId, username)
    await store.advanceVaultVersion(userId, sealed.version)
  })
  return { userId, vaultKey, vaultVersion: sealed.version, accountKeyPair, accountPublicKey }
}

/** Null when the envelope does not fit this browser, so that only the password can open the vault. */
async function openWithDevice(
  session: Session,
  sealed: SessionVault,
  local: StoredDevice,
  accountPublicKey: Bytes,
): Promise<Vault | null> {
  const userId = session.user.id
  const scope = { userId, deviceId: local.deviceId, vaultVersion: sealed.version }
  let vaultKey: Vault['vaultKey']
  try {
    vaultKey = await openVaultKeyForDevice(local.keyPair, accountPublicKey, fromBase64Url(sealed.device_envelope), scope)
  } catch (error) {
    if (error instanceof CryptoError) return null
    throw error
  }
  const vault = await openSealedVault(session, sealed, vaultKey, accountPublicKey)
  await withKeyStore((store) => store.activateDevice(userId, local.deviceId))
  return vault
}

/** The password authenticates the vault key, which in turn authenticates the account key. */
async function openWithPassword(
  session: Session,
  sealed: SessionVault,
  { wrapKey, authKey }: SignIn['password'],
  accountPublicKey: Bytes,
): Promise<Vault> {
  const scope = { userId: session.user.id, vaultVersion: sealed.version }
  const vaultKey = await openVaultKeyWithPassword(wrapKey, fromBase64Url(sealed.password_envelope), scope)
  const vault = await openSealedVault(session, sealed, vaultKey, accountPublicKey)
  await registerThisDevice(vault, authKey)
  return vault
}

/** Derives the password keys and proves them against the user's own vault envelope. */
export async function checkPassword(session: Session, sealed: SessionVault, password: string) {
  const keys = await derivePasswordKeys(password, sealed.kdf)
  const scope = { userId: session.user.id, vaultVersion: sealed.version }
  try {
    await openVaultKeyWithPassword(keys.wrapKey, fromBase64Url(sealed.password_envelope), scope)
  } catch (error) {
    if (error instanceof DecryptionError) throw new WrongPasswordError()
    throw error
  }
  return keys
}

async function evaluate(session: Session, password: SignIn['password'] | undefined): Promise<UnlockResult> {
  const { user, device, vault: sealed } = session
  const accountPublicKey = fromBase64Url(session.account_public_key)
  const { isNamed, pin, local } = await withKeyStore(async (store) => ({
    isNamed: await store.checkAccountName(user.id, user.username),
    pin: await store.getPinnedAccountKey(user.id),
    local: device && (await store.findDevice(user.id, device.id)),
  }))
  if (pin && !equalBytes(pin, accountPublicKey)) return { kind: 'locked', reason: 'key-changed' }
  if (sealed) await withKeyStore((store) => store.checkVaultVersion(user.id, sealed.version))
  // Without a proven account key anyone could have sealed the envelope of this device.
  if (isNamed && local && sealed) {
    const vault = await openWithDevice(session, sealed, local, accountPublicKey)
    if (vault) return { kind: 'unlocked', vault }
  }
  if (!sealed || !password) return { kind: 'locked', reason: 'password' }
  return { kind: 'unlocked', vault: await openWithPassword(session, sealed, password, accountPublicKey) }
}

export async function unlock(session: Session, password?: SignIn['password']): Promise<UnlockResult> {
  try {
    return await evaluate(session, password)
  } catch (error) {
    if (error instanceof PinnedKeyMismatchError) return { kind: 'locked', reason: 'key-changed' }
    if (error instanceof VaultRollbackError) return { kind: 'locked', reason: 'rolled-back' }
    if (error instanceof AccountNameMismatchError) return { kind: 'locked', reason: 'other-account' }
    if (error instanceof KeyStorageError) return { kind: 'locked', reason: 'no-storage' }
    if (error instanceof CryptoError) return { kind: 'locked', reason: 'damaged' }
    throw error
  }
}
