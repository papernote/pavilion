import { fromBase64Url, toBase64Url, utf8, type Bytes } from './bytes'
import { contentLayout, type ContentLayout } from './content'
import { contexts } from './contexts'
import { openEnvelope, sealEnvelope } from './envelope'
import { FormatError, UnsupportedVersionError } from './errors'
import {
  assertKeyLength,
  deriveId,
  deriveSafeHeaderKey,
  deriveSafeIndexKey,
  deriveSafePasswordKey,
  type ContentKey,
  type SafeKey,
  type VaultKey,
} from './keys'
import { isValidName } from './metadata'
import { checkNewPassword, deriveMaster, newKdf, type Kdf } from './password'

/** Every block holds this much plaintext, so that its length says nothing about the file. */
export const SAFE_BLOCK_SIZE = 1048576
const HEADER_LENGTH = 2048
const MIN_INDEX_LENGTH = 65536
const MAX_INDEX_LENGTH = 16777216
const SPACE = 0x20

export interface SafeScope {
  userId: string
  safeId: string
}

/** What the account key alone reveals about a safe; the key inside still needs the password. */
export interface SafeHeader {
  name: string
  kdf: Kdf
  keyEnvelope: Bytes
}

export class SafeFullError extends FormatError {
  override name = 'SafeFullError'
}

function pad(json: Bytes, length: number): Bytes {
  const padded = new Uint8Array(length).fill(SPACE)
  padded.set(json)
  return padded
}

function parseVersioned(plaintext: Bytes): Record<string, unknown> {
  let value: unknown
  try {
    value = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(plaintext))
  } catch {
    throw new FormatError('Safe data is not valid UTF-8 JSON')
  }
  if (typeof value !== 'object' || value === null || !('v' in value)) throw new FormatError('Invalid safe data')
  if (value.v !== 1) throw new UnsupportedVersionError('Unsupported safe version')
  return { ...value }
}

export async function sealSafeKey(password: string, key: SafeKey, scope: SafeScope): Promise<Pick<SafeHeader, 'kdf' | 'keyEnvelope'>> {
  checkNewPassword(password)
  const kdf = newKdf(131072)
  const master = await deriveMaster(password, kdf)
  const wrapKey = await deriveSafePasswordKey(master)
  master.fill(0)
  return { kdf, keyEnvelope: await sealEnvelope(wrapKey, utf8(contexts.safeKey(scope.userId, scope.safeId)), key) }
}

/** Throws a DecryptionError for a wrong password. */
export async function openSafeKey(password: string, { kdf, keyEnvelope }: SafeHeader, scope: SafeScope): Promise<SafeKey> {
  const master = await deriveMaster(password, kdf)
  const wrapKey = await deriveSafePasswordKey(master)
  master.fill(0)
  return assertKeyLength(await openEnvelope(wrapKey, utf8(contexts.safeKey(scope.userId, scope.safeId)), keyEnvelope))
}

export async function sealSafeHeader(vault: VaultKey, header: SafeHeader, { userId, safeId }: SafeScope): Promise<Bytes> {
  if (!isValidName(header.name)) throw new FormatError('Invalid name')
  const json = utf8(JSON.stringify({ v: 1, name: header.name, kdf: header.kdf, key: toBase64Url(header.keyEnvelope) }))
  if (json.length > HEADER_LENGTH) throw new FormatError('Safe header is too long')
  return sealEnvelope(await deriveSafeHeaderKey(vault), utf8(contexts.safeHeader(userId, safeId)), pad(json, HEADER_LENGTH))
}

export async function openSafeHeader(vault: VaultKey, envelope: Bytes, { userId, safeId }: SafeScope): Promise<SafeHeader> {
  const plaintext = await openEnvelope(await deriveSafeHeaderKey(vault), utf8(contexts.safeHeader(userId, safeId)), envelope)
  const { name, kdf, key } = parseVersioned(plaintext)
  if (typeof name !== 'string' || !isValidName(name) || typeof kdf !== 'object' || kdf === null || typeof key !== 'string') {
    throw new FormatError('Invalid safe header')
  }
  return { name, kdf: kdf as Kdf, keyEnvelope: fromBase64Url(key) }
}

/** Needs no password of the safe, because only the outer layer changes. */
export async function resealSafeHeader(from: VaultKey, to: VaultKey, envelope: Bytes, scope: SafeScope): Promise<Bytes> {
  return sealSafeHeader(to, await openSafeHeader(from, envelope, scope), scope)
}

/** The revision is authenticated, so the server cannot pass off an old index as the current one. */
export async function sealSafeIndex(key: SafeKey, safeId: string, revision: number, index: object): Promise<Bytes> {
  const json = utf8(JSON.stringify({ v: 1, ...index }))
  if (json.length > MAX_INDEX_LENGTH) throw new SafeFullError('The index is full')
  let length = MIN_INDEX_LENGTH
  while (length < json.length) length *= 2
  return sealEnvelope(await deriveSafeIndexKey(key), utf8(contexts.safeIndex(safeId, revision)), pad(json, length))
}

export async function openSafeIndex(key: SafeKey, safeId: string, revision: number, envelope: Bytes): Promise<Record<string, unknown>> {
  return parseVersioned(await openEnvelope(await deriveSafeIndexKey(key), utf8(contexts.safeIndex(safeId, revision)), envelope))
}

const blockCount = (size: number) => Math.max(1, Math.ceil(size / SAFE_BLOCK_SIZE))

/** The last block is padded, so the layout is larger than the file; its real size is only in the index. */
export const safeLayout = (contentId: string, size: number): ContentLayout =>
  contentLayout(contentId, blockCount(size) * SAFE_BLOCK_SIZE, SAFE_BLOCK_SIZE)

/** The server cannot tell which blocks belong to one file, because their IDs come from its key. */
export const safeBlockId = (key: ContentKey, index: number) => deriveId(key, `safe-block/${index}`)

export const safeBlockIds = (key: ContentKey, size: number): Promise<string[]> =>
  Promise.all(Array.from({ length: blockCount(size) }, (_, index) => safeBlockId(key, index)))
