import { concat, equalBytes, fromHex, sha256, utf8, type Bytes } from './bytes'
import { assertId } from './contexts'
import {
  NONCE_LENGTH,
  openEnvelope,
  openRecord,
  sealEnvelope,
  sealRecord,
  TAG_LENGTH,
} from './envelope'
import {
  FormatError,
  IntegrityError,
  UnsupportedAlgorithmError,
  UnsupportedVersionError,
} from './errors'
import { importAesKey, type ContentKey } from './keys'

export const DEFAULT_CHUNK_SIZE = 4194304
const MIN_CHUNK_SIZE = 65536
const MAX_CHUNK_SIZE = 16777216
const MAX_CHUNKS = 1048576
const MANIFEST_LENGTH = 56
const HASH_LENGTH = 32

export interface ContentLayout {
  contentId: string
  chunkSize: number
  plaintextSize: number
  chunkCount: number
}

export interface Manifest extends ContentLayout {
  root: Bytes
}

export interface EncryptedChunk {
  record: Bytes
  hash: Bytes
}

export function contentLayout(
  contentId: string,
  plaintextSize: number,
  chunkSize = DEFAULT_CHUNK_SIZE,
): ContentLayout {
  assertId(contentId)
  const isPowerOfTwo = Number.isInteger(Math.log2(chunkSize))
  if (!isPowerOfTwo || chunkSize < MIN_CHUNK_SIZE || chunkSize > MAX_CHUNK_SIZE) {
    throw new FormatError('Invalid chunk size')
  }
  if (!Number.isSafeInteger(plaintextSize) || plaintextSize < 0) {
    throw new FormatError('Invalid content size')
  }
  const chunkCount = Math.ceil(plaintextSize / chunkSize)
  if (chunkCount > MAX_CHUNKS) throw new FormatError('Content has too many chunks')
  return { contentId, chunkSize, plaintextSize, chunkCount }
}

export function chunkRange(layout: ContentLayout, index: number): { start: number; end: number } {
  if (!Number.isInteger(index) || index < 0 || index >= layout.chunkCount) {
    throw new FormatError('Chunk index out of range')
  }
  const start = index * layout.chunkSize
  return { start, end: Math.min(start + layout.chunkSize, layout.plaintextSize) }
}

function recordLength(layout: ContentLayout, index: number): number {
  const { start, end } = chunkRange(layout, index)
  return NONCE_LENGTH + (end - start) + TAG_LENGTH
}

export function encryptedSize(layout: ContentLayout): number {
  return layout.plaintextSize + layout.chunkCount * (NONCE_LENGTH + TAG_LENGTH)
}

function chunkAad(layout: ContentLayout, index: number): Bytes {
  const numbers = new DataView(new ArrayBuffer(8))
  numbers.setUint32(0, index)
  numbers.setUint32(4, layout.chunkSize)
  return concat(
    utf8('PVC1'),
    Uint8Array.of(1),
    fromHex(layout.contentId),
    new Uint8Array(numbers.buffer),
  )
}

function manifestAad(contentId: string): Bytes {
  return concat(utf8('PVM1'), Uint8Array.of(1), fromHex(assertId(contentId)))
}

export async function encryptChunk(
  key: ContentKey,
  layout: ContentLayout,
  index: number,
  plaintext: Bytes,
): Promise<EncryptedChunk> {
  const { start, end } = chunkRange(layout, index)
  if (plaintext.length !== end - start) throw new FormatError('Wrong chunk length')
  const record = await sealRecord(await importAesKey(key), chunkAad(layout, index), plaintext)
  return { record, hash: await sha256(record) }
}

/** Authenticates one chunk only; the whole content is verified by decryptContent. */
export async function decryptChunk(
  key: ContentKey,
  layout: ContentLayout,
  index: number,
  record: Bytes,
): Promise<Bytes> {
  if (record.length !== recordLength(layout, index)) throw new FormatError('Wrong record length')
  return openRecord(await importAesKey(key), chunkAad(layout, index), record)
}

export async function recordsRoot(hashes: readonly Bytes[]): Promise<Bytes> {
  if (hashes.some((hash) => hash.length !== HASH_LENGTH)) throw new FormatError('Invalid hash')
  return sha256(concat(...hashes))
}

export async function sealManifest(
  key: ContentKey,
  layout: ContentLayout,
  hashes: readonly Bytes[],
): Promise<{ envelope: Bytes; root: Bytes }> {
  const checked = contentLayout(layout.contentId, layout.plaintextSize, layout.chunkSize)
  if (hashes.length !== checked.chunkCount) throw new FormatError('Missing chunk hashes')
  const root = await recordsRoot(hashes)
  const plaintext = new Uint8Array(MANIFEST_LENGTH)
  plaintext.set(utf8('PVM1'))
  plaintext.set([1, 1], 4)
  const view = new DataView(plaintext.buffer)
  view.setUint32(8, checked.chunkSize)
  view.setUint32(12, checked.chunkCount)
  view.setBigUint64(16, BigInt(checked.plaintextSize))
  plaintext.set(root, 24)
  const envelope = await sealEnvelope(
    await importAesKey(key),
    manifestAad(layout.contentId),
    plaintext,
  )
  return { envelope, root }
}

function parseManifest(contentId: string, plaintext: Bytes): Manifest {
  if (!equalBytes(plaintext.subarray(0, 4), utf8('PVM1'))) throw new FormatError('Not a manifest')
  if (plaintext[4] !== 1) throw new UnsupportedVersionError('Unsupported manifest version')
  if (plaintext[5] !== 1) throw new UnsupportedAlgorithmError('Unsupported manifest algorithm')
  if (plaintext.length !== MANIFEST_LENGTH) throw new FormatError('Wrong manifest length')
  const view = new DataView(plaintext.buffer, plaintext.byteOffset, plaintext.length)
  if (view.getUint16(6) !== 0) throw new FormatError('Reserved manifest field is not zero')
  const size = view.getBigUint64(16)
  if (size > BigInt(MAX_CHUNK_SIZE * MAX_CHUNKS)) throw new FormatError('Content is too large')
  const layout = contentLayout(contentId, Number(size), view.getUint32(8))
  if (layout.chunkCount !== view.getUint32(12)) throw new FormatError('Wrong chunk count')
  return { ...layout, root: plaintext.slice(24) }
}

interface EncryptedContent {
  contentId: string
  manifestEnvelope: Bytes
  /** Values claimed by the API, which must agree with the manifest. */
  chunkSize: number
  chunkCount: number
}

/** A manifest that is already open comes from an index that was authenticated as a whole. */
export type ContentSource = EncryptedContent | Manifest

export async function openManifest(key: ContentKey, content: ContentSource): Promise<Manifest> {
  if ('root' in content) return content
  const aad = manifestAad(content.contentId)
  const plaintext = await openEnvelope(await importAesKey(key), aad, content.manifestEnvelope)
  const manifest = parseManifest(content.contentId, plaintext)
  if (manifest.chunkSize !== content.chunkSize || manifest.chunkCount !== content.chunkCount) {
    throw new IntegrityError('Server chunk layout differs from the manifest')
  }
  return manifest
}

export interface ContentSink {
  write(plaintext: Bytes, index: number): void | Promise<void>
  /** Called once, only after the records root has been verified. */
  complete(manifest: Manifest): void | Promise<void>
  /** Called on any failure; everything written so far must be discarded. */
  abort(reason: unknown): void | Promise<void>
}

type ChunkSource = (index: number, signal?: AbortSignal) => Promise<Bytes>

export async function decryptContent(
  key: ContentKey,
  content: ContentSource,
  source: ChunkSource,
  sink: ContentSink,
  signal?: AbortSignal,
): Promise<Manifest> {
  try {
    const manifest = await openManifest(key, content)
    const hashes = new Uint8Array(manifest.chunkCount * HASH_LENGTH)
    for (let index = 0; index < manifest.chunkCount; index++) {
      signal?.throwIfAborted()
      const record = await source(index, signal)
      if (record.length !== recordLength(manifest, index)) {
        throw new IntegrityError('Wrong record length')
      }
      const [hash, plaintext] = await Promise.all([sha256(record), decryptChunk(key, manifest, index, record)])
      hashes.set(hash, index * HASH_LENGTH)
      await sink.write(plaintext, index)
    }
    if (!equalBytes(await sha256(hashes), manifest.root)) {
      throw new IntegrityError('Content does not match its manifest')
    }
    signal?.throwIfAborted()
    await sink.complete(manifest)
    return manifest
  } catch (error) {
    await sink.abort(error)
    throw error
  }
}
