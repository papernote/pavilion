import { randomBytes, toHex, utf8, type Bytes } from './bytes'
import { FormatError } from './errors'

declare const keyBrand: unique symbol
type SecretKey<Kind extends string> = Bytes & { readonly [keyBrand]: Record<Kind, true> }

export type VaultKey = SecretKey<'vault'>
export type NodeKey = SecretKey<'node'>
export type ContentKey = SecretKey<'content'>
export type LinkSecret = SecretKey<'link'>
export type ShareKey = SecretKey<'share'>
/** The key of what the interface calls a vault; VaultKey is the key of the whole account. */
export type SafeKey = SecretKey<'safe'>

type AnyKey = VaultKey & NodeKey & ContentKey & LinkSecret & ShareKey & SafeKey

export function assertKeyLength(key: Bytes): AnyKey {
  if (key.length !== 32) throw new FormatError('Key must be 32 bytes')
  return key as AnyKey
}

export const generateVaultKey = () => randomBytes(32) as VaultKey
export const generateNodeKey = () => randomBytes(32) as NodeKey
export const generateContentKey = () => randomBytes(32) as ContentKey
export const generateLinkSecret = () => randomBytes(32) as LinkSecret
export const generateShareKey = () => randomBytes(32) as ShareKey
export const generateSafeKey = () => randomBytes(32) as SafeKey

async function hkdfParams(ikm: Bytes, label: string) {
  return {
    base: await crypto.subtle.importKey('raw', ikm, 'HKDF', false, ['deriveKey', 'deriveBits']),
    algorithm: {
      name: 'HKDF',
      hash: 'SHA-256',
      salt: new Uint8Array(0),
      info: utf8(`pavilion/v1/${label}`),
    },
  }
}

async function deriveSecret(ikm: Bytes, label: string): Promise<Bytes> {
  const { base, algorithm } = await hkdfParams(ikm, label)
  return new Uint8Array(await crypto.subtle.deriveBits(algorithm, base, 256))
}

async function deriveWrapKey(ikm: Bytes, label: string): Promise<CryptoKey> {
  const { base, algorithm } = await hkdfParams(ikm, label)
  return crypto.subtle.deriveKey(algorithm, base, { name: 'AES-GCM', length: 256 }, false, [
    'encrypt',
    'decrypt',
  ])
}

export const deriveAuthKey = (master: Bytes) => deriveSecret(master, 'auth')
export const derivePasswordWrapKey = (master: Bytes) => deriveWrapKey(master, 'password-wrap')
export const deriveRecoveryAuth = (recoveryKey: Bytes) => deriveSecret(recoveryKey, 'recovery-auth')
export const deriveRecoveryWrapKey = (recoveryKey: Bytes) =>
  deriveWrapKey(recoveryKey, 'recovery-wrap')

const nodeWrapKeys = new WeakMap<VaultKey, Promise<CryptoKey>>()

/** Derived once per vault key, because every listed node needs it. */
export function deriveNodeWrapKey(vaultKey: VaultKey): Promise<CryptoKey> {
  let wrapKey = nodeWrapKeys.get(vaultKey)
  if (!wrapKey) nodeWrapKeys.set(vaultKey, (wrapKey = deriveWrapKey(vaultKey, 'node-wrap')))
  return wrapKey
}

export const deriveAccountWrapKey = (vaultKey: VaultKey) => deriveWrapKey(vaultKey, 'account-wrap')
export const deriveLinkWrapKey = (secret: LinkSecret) => deriveWrapKey(secret, 'link-wrap')
export const deriveShareOwnerWrapKey = (vaultKey: VaultKey) => deriveWrapKey(vaultKey, 'share-owner-wrap')
/** Both take the secret of the link followed by the master of its password. */
export const deriveLinkPasswordWrapKey = (secrets: Bytes) => deriveWrapKey(secrets, 'link-password-wrap')
export const deriveLinkPasswordProof = (secrets: Bytes) => deriveSecret(secrets, 'link-password-proof')
export const deriveSafeHeaderKey = (vaultKey: VaultKey) => deriveWrapKey(vaultKey, 'safe-header')
export const deriveSafePasswordKey = (master: Bytes) => deriveWrapKey(master, 'safe-password')
export const deriveSafeIndexKey = (safeKey: SafeKey) => deriveWrapKey(safeKey, 'safe-index')

/** An ID that looks random to everyone without the key. */
export async function deriveId(key: ContentKey, label: string): Promise<string> {
  return toHex((await deriveSecret(key, label)).subarray(0, 16))
}

export function importAesKey(key: NodeKey | ContentKey | ShareKey): Promise<CryptoKey> {
  return crypto.subtle.importKey('raw', assertKeyLength(key), 'AES-GCM', false, [
    'encrypt',
    'decrypt',
  ])
}
