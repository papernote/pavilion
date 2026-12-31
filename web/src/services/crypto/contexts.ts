import { randomBytes, toHex } from './bytes'
import { FormatError } from './errors'

declare const contextBrand: unique symbol
export type Context = string & { readonly [contextBrand]: true }

export function newId(): string {
  return toHex(randomBytes(16))
}

export function assertId(id: string): string {
  if (!/^[0-9a-f]{32}$/.test(id)) throw new FormatError('Invalid ID')
  return id
}

function assertVaultVersion(version: number): string {
  if (!Number.isSafeInteger(version) || version < 1) throw new FormatError('Invalid vault version')
  return String(version)
}

function assertRevision(revision: number): string {
  if (!Number.isSafeInteger(revision) || revision < 1) throw new FormatError('Invalid revision')
  return String(revision)
}

function build(kind: string, ...fields: string[]): Context {
  return [`pavilion/v1/${kind}`, ...fields].join('|') as Context
}

export const contexts = {
  vaultKeyPassword: (userId: string, vaultVersion: number) =>
    build('vault-key/password', assertId(userId), assertVaultVersion(vaultVersion)),
  vaultKeyRecovery: (userId: string, vaultVersion: number) =>
    build('vault-key/recovery', assertId(userId), assertVaultVersion(vaultVersion)),
  accountKey: (userId: string) => build('account-key', assertId(userId)),
  nodeKey: (userId: string, nodeId: string) =>
    build('node-key', assertId(userId), assertId(nodeId)),
  nodeMetadata: (nodeId: string) => build('node-meta', assertId(nodeId)),
  contentKey: (nodeId: string, contentId: string) =>
    build('content-key', assertId(nodeId), assertId(contentId)),
  /** Only for this browser's own upload state; never sent to the server. */
  localChunk: (contentId: string, index: number) => build('local-chunk', assertId(contentId), String(index)),
  /** For the key of a share, sealed under the secret of its link. */
  link: (shareId: string) => build('link', assertId(shareId)),
  /** For the key of a share whose link also needs a password. */
  linkPassword: (shareId: string) => build('link-password', assertId(shareId)),
  /** For the copy of a share key that lets its owner add items later. */
  shareOwner: (userId: string, shareId: string) => build('share-owner', assertId(userId), assertId(shareId)),
  /** For a node key, sealed under the key of a share. */
  shareItem: (shareId: string, nodeId: string) => build('share-item', assertId(shareId), assertId(nodeId)),
  device: (userId: string, deviceId: string, vaultVersion: number) =>
    build('device', assertId(userId), assertId(deviceId), assertVaultVersion(vaultVersion)),
  share: (shareId: string, ownerId: string, recipientId: string) =>
    build('share', assertId(shareId), assertId(ownerId), assertId(recipientId)),
  safeHeader: (userId: string, safeId: string) => build('safe-header', assertId(userId), assertId(safeId)),
  safeKey: (userId: string, safeId: string) => build('safe-key', assertId(userId), assertId(safeId)),
  safeIndex: (safeId: string, revision: number) => build('safe-index', assertId(safeId), assertRevision(revision)),
}
