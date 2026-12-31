import { concat, equalBytes, fromBase64Url, toBase64Url, utf8, type Bytes } from './bytes'
import { assertId, contexts, type Context } from './contexts'
import { matchesEnvelope, openEnvelope, sealEnvelope } from './envelope'
import { PinnedKeyMismatchError } from './errors'
import { openHpke, sealHpke } from './hpke'
import {
  generateAccountPrivateKey,
  importAccountKeyPair,
  type AccountKeyPair,
  type DeviceKeyPair,
} from './keyPairs'
import {
  assertKeyLength,
  deriveAccountWrapKey,
  deriveLinkPasswordProof,
  deriveLinkPasswordWrapKey,
  deriveLinkWrapKey,
  deriveNodeWrapKey,
  deriveShareOwnerWrapKey,
  importAesKey,
  type ContentKey,
  type LinkSecret,
  type NodeKey,
  type ShareKey,
  type VaultKey,
} from './keys'
import { decodeMetadata, encodeMetadata, type NodeMetadata } from './metadata'
import { checkLinkPassword, deriveMaster, newKdf, type Kdf } from './password'

export interface VaultScope {
  userId: string
  vaultVersion: number
}

interface DeviceScope extends VaultScope {
  deviceId: string
}

interface ShareScope {
  shareId: string
  ownerId: string
  recipientId: string
}

const seal = (key: CryptoKey, context: Context, plaintext: Bytes) =>
  sealEnvelope(key, utf8(context), plaintext)

async function openKey(key: CryptoKey, context: Context, envelope: Bytes) {
  return assertKeyLength(await openEnvelope(key, utf8(context), envelope))
}

export const sealVaultKeyWithPassword = (wrapKey: CryptoKey, vault: VaultKey, scope: VaultScope) =>
  seal(wrapKey, contexts.vaultKeyPassword(scope.userId, scope.vaultVersion), vault)

export const openVaultKeyWithPassword = (
  wrapKey: CryptoKey,
  envelope: Bytes,
  scope: VaultScope,
): Promise<VaultKey> =>
  openKey(wrapKey, contexts.vaultKeyPassword(scope.userId, scope.vaultVersion), envelope)

/** Tests a password without its envelope, which only someone who holds the vault key can do. */
export const isVaultPassword = (wrapKey: CryptoKey, vault: VaultKey, check: Bytes, scope: VaultScope): Promise<boolean> =>
  matchesEnvelope(wrapKey, utf8(contexts.vaultKeyPassword(scope.userId, scope.vaultVersion)), vault, check)

export const sealVaultKeyWithRecovery = (wrapKey: CryptoKey, vault: VaultKey, scope: VaultScope) =>
  seal(wrapKey, contexts.vaultKeyRecovery(scope.userId, scope.vaultVersion), vault)

export const openVaultKeyWithRecovery = (
  wrapKey: CryptoKey,
  envelope: Bytes,
  scope: VaultScope,
): Promise<VaultKey> =>
  openKey(wrapKey, contexts.vaultKeyRecovery(scope.userId, scope.vaultVersion), envelope)

export const sealVaultKeyForDevice = (
  sender: AccountKeyPair,
  devicePublicKey: Bytes,
  vault: VaultKey,
  scope: DeviceScope,
) =>
  sealHpke(
    sender,
    devicePublicKey,
    contexts.device(scope.userId, scope.deviceId, scope.vaultVersion),
    vault,
  )

export async function openVaultKeyForDevice(
  device: DeviceKeyPair,
  accountPublicKey: Bytes,
  envelope: Bytes,
  scope: DeviceScope,
): Promise<VaultKey> {
  const context = contexts.device(scope.userId, scope.deviceId, scope.vaultVersion)
  return assertKeyLength(await openHpke(device, accountPublicKey, context, envelope))
}

export async function createAccountKey(
  vault: VaultKey,
  userId: string,
): Promise<{ account: AccountKeyPair; envelope: Bytes }> {
  const privateKey = await generateAccountPrivateKey()
  try {
    const wrapKey = await deriveAccountWrapKey(vault)
    return {
      account: await importAccountKeyPair(privateKey),
      envelope: await seal(wrapKey, contexts.accountKey(userId), privateKey),
    }
  } finally {
    privateKey.fill(0)
  }
}

async function openAccountPrivateKey(vault: VaultKey, envelope: Bytes, userId: string): Promise<Bytes> {
  const wrapKey = await deriveAccountWrapKey(vault)
  return openEnvelope(wrapKey, utf8(contexts.accountKey(userId)), envelope)
}

/** Pass null as the pinned key only after recovery, when no key is pinned yet. */
export async function openAccountKey(
  vault: VaultKey,
  envelope: Bytes,
  userId: string,
  pinnedPublicKey: Bytes | null,
): Promise<AccountKeyPair> {
  const privateKey = await openAccountPrivateKey(vault, envelope, userId)
  try {
    const account = await importAccountKeyPair(privateKey)
    if (pinnedPublicKey && !equalBytes(account.publicKey, pinnedPublicKey)) {
      throw new PinnedKeyMismatchError('The account key differs from the pinned key')
    }
    return account
  } finally {
    privateKey.fill(0)
  }
}

export async function resealAccountKey(
  from: VaultKey,
  to: VaultKey,
  envelope: Bytes,
  userId: string,
  accountPublicKey: Bytes,
): Promise<Bytes> {
  const privateKey = await openAccountPrivateKey(from, envelope, userId)
  try {
    const { publicKey } = await importAccountKeyPair(privateKey)
    if (!equalBytes(publicKey, accountPublicKey)) {
      throw new PinnedKeyMismatchError('The account key differs from the pinned key')
    }
    return await seal(await deriveAccountWrapKey(to), contexts.accountKey(userId), privateKey)
  } finally {
    privateKey.fill(0)
  }
}

export async function sealNodeKey(
  vault: VaultKey,
  nodeKey: NodeKey,
  userId: string,
  nodeId: string,
): Promise<Bytes> {
  assertKeyLength(nodeKey)
  return seal(await deriveNodeWrapKey(vault), contexts.nodeKey(userId, nodeId), nodeKey)
}

export async function openNodeKey(
  vault: VaultKey,
  envelope: Bytes,
  userId: string,
  nodeId: string,
): Promise<NodeKey> {
  return openKey(await deriveNodeWrapKey(vault), contexts.nodeKey(userId, nodeId), envelope)
}

export async function resealNodeKey(
  from: VaultKey,
  to: VaultKey,
  envelope: Bytes,
  userId: string,
  nodeId: string,
): Promise<Bytes> {
  return sealNodeKey(to, await openNodeKey(from, envelope, userId, nodeId), userId, nodeId)
}

export async function sealMetadata(
  nodeKey: NodeKey,
  metadata: NodeMetadata,
  nodeId: string,
): Promise<Bytes> {
  return seal(await importAesKey(nodeKey), contexts.nodeMetadata(nodeId), encodeMetadata(metadata))
}

export async function openMetadata(
  nodeKey: NodeKey,
  envelope: Bytes,
  nodeId: string,
): Promise<NodeMetadata> {
  const aad = utf8(contexts.nodeMetadata(nodeId))
  return decodeMetadata(await openEnvelope(await importAesKey(nodeKey), aad, envelope))
}

export async function sealContentKey(
  nodeKey: NodeKey,
  contentKey: ContentKey,
  nodeId: string,
  contentId: string,
): Promise<Bytes> {
  assertKeyLength(contentKey)
  return seal(await importAesKey(nodeKey), contexts.contentKey(nodeId, contentId), contentKey)
}

export async function openContentKey(
  nodeKey: NodeKey,
  envelope: Bytes,
  nodeId: string,
  contentId: string,
): Promise<ContentKey> {
  return openKey(await importAesKey(nodeKey), contexts.contentKey(nodeId, contentId), envelope)
}

export async function sealShareKeyForLink(secret: LinkSecret, shareKey: ShareKey, shareId: string): Promise<Bytes> {
  assertKeyLength(shareKey)
  return seal(await deriveLinkWrapKey(secret), contexts.link(shareId), shareKey)
}

export async function openShareKeyFromLink(secret: LinkSecret, envelope: Bytes, shareId: string): Promise<ShareKey> {
  return openKey(await deriveLinkWrapKey(secret), contexts.link(shareId), envelope)
}

export interface LinkPasswordKeys {
  wrapKey: CryptoKey
  /** Proves the password to the server, which cannot open anything with it. */
  proof: Bytes
}

export async function deriveLinkPasswordKeys(secret: LinkSecret, password: string, kdf: Kdf): Promise<LinkPasswordKeys> {
  const master = await deriveMaster(password, kdf)
  const secrets = concat(assertKeyLength(secret), master)
  const [wrapKey, proof] = await Promise.all([deriveLinkPasswordWrapKey(secrets), deriveLinkPasswordProof(secrets)])
  master.fill(0)
  secrets.fill(0)
  return { wrapKey, proof }
}

export async function createLinkPasswordKeys(secret: LinkSecret, password: string): Promise<LinkPasswordKeys & { kdf: Kdf }> {
  checkLinkPassword(password)
  const kdf = newKdf()
  return { kdf, ...(await deriveLinkPasswordKeys(secret, password, kdf)) }
}

export async function sealShareKeyForLinkPassword(wrapKey: CryptoKey, shareKey: ShareKey, shareId: string): Promise<Bytes> {
  return seal(wrapKey, contexts.linkPassword(shareId), assertKeyLength(shareKey))
}

export const openShareKeyFromLinkPassword = (wrapKey: CryptoKey, envelope: Bytes, shareId: string): Promise<ShareKey> =>
  openKey(wrapKey, contexts.linkPassword(shareId), envelope)

export async function sealShareKeyForOwner(vault: VaultKey, shareKey: ShareKey, userId: string, shareId: string): Promise<Bytes> {
  return seal(await deriveShareOwnerWrapKey(vault), contexts.shareOwner(userId, shareId), assertKeyLength(shareKey))
}

export async function openShareKeyForOwner(vault: VaultKey, envelope: Bytes, userId: string, shareId: string): Promise<ShareKey> {
  return openKey(await deriveShareOwnerWrapKey(vault), contexts.shareOwner(userId, shareId), envelope)
}

export async function resealShareKeyForOwner(from: VaultKey, to: VaultKey, envelope: Bytes, userId: string, shareId: string): Promise<Bytes> {
  return sealShareKeyForOwner(to, await openShareKeyForOwner(from, envelope, userId, shareId), userId, shareId)
}

const shareContext = (scope: ShareScope) => contexts.share(scope.shareId, scope.ownerId, scope.recipientId)

export const sealShareKeyForUser = (
  owner: AccountKeyPair,
  recipientPublicKey: Bytes,
  shareKey: ShareKey,
  scope: ShareScope,
) => sealHpke(owner, recipientPublicKey, shareContext(scope), shareKey)

export async function openShareKeyFromUser(
  recipient: AccountKeyPair,
  ownerPublicKey: Bytes,
  envelope: Bytes,
  scope: ShareScope,
): Promise<ShareKey> {
  return assertKeyLength(await openHpke(recipient, ownerPublicKey, shareContext(scope), envelope))
}

export async function sealSharedNodeKey(shareKey: ShareKey, nodeKey: NodeKey, shareId: string, nodeId: string): Promise<Bytes> {
  assertKeyLength(nodeKey)
  return seal(await importAesKey(shareKey), contexts.shareItem(shareId, nodeId), nodeKey)
}

export async function openSharedNodeKey(shareKey: ShareKey, envelope: Bytes, shareId: string, nodeId: string): Promise<NodeKey> {
  return openKey(await importAesKey(shareKey), contexts.shareItem(shareId, nodeId), envelope)
}

export function formatShareLink(origin: string, shareId: string, secret: LinkSecret): string {
  return `${origin}/s/${assertId(shareId)}#${toBase64Url(assertKeyLength(secret))}`
}

export function parseLinkFragment(fragment: string): LinkSecret {
  return assertKeyLength(fromBase64Url(fragment.replace(/^#/, '')))
}
