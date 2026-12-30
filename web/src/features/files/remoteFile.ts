import { api } from '@/services/api/client'
import {
  decryptChunk,
  decryptContent,
  fromBase64Url,
  openContentKey,
  openManifest,
  type Bytes,
  type ContentKey,
  type ContentSink,
  type ContentSource,
  type Manifest,
  type NodeMetadata,
} from '@/services/crypto'
import { withRetry } from '@/utils/retry'
import type { ReadableItem } from './item'

const CHUNKS_AHEAD = 3

/** Encrypted content that can be previewed and downloaded, wherever its records come from. */
export interface RemoteFile {
  name: string
  mime: string | undefined
  /** Derived from the stored size; the manifest has the final word. */
  size: number
  content: ContentSource
  openKey: () => Promise<ContentKey>
  fetchChunk: (index: number, signal: AbortSignal) => Promise<Bytes>
  /** The last chunks contain more than the file, which ends after its size. */
  isPadded?: boolean
  /** Set for files in a vault, whose transfers end with it. */
  safeId?: string
}

const files = new WeakMap<NodeMetadata, RemoteFile>()

/** Returns the same object until the name or the content changes. */
export function remoteFile({ id, node, meta, key, size }: ReadableItem): RemoteFile | null {
  const { content } = node
  if (!content) return null
  const known = files.get(meta)
  if (known?.content.contentId === content.id) return known
  const file: RemoteFile = {
    name: meta.name,
    mime: meta.mime,
    size: size ?? 0,
    content: {
      contentId: content.id,
      manifestEnvelope: fromBase64Url(content.manifest_envelope),
      chunkSize: content.chunk_size,
      chunkCount: content.chunk_count,
    },
    openKey: () => openContentKey(key, fromBase64Url(content.key_envelope), id, content.id),
    fetchChunk: (index, signal) => api.getBytes(`/nodes/${id}/content/${content.id}/chunks/${index}`, { signal }),
  }
  files.set(meta, file)
  return file
}

/** Makes a file known whose content is not stored in a node of its own. */
export function provideFile(meta: NodeMetadata, file: RemoteFile) {
  files.set(meta, file)
}

const withoutPadding = (file: RemoteFile, plaintext: Bytes, offset: number): Bytes =>
  file.isPadded ? plaintext.subarray(0, Math.max(0, file.size - offset)) : plaintext

export interface ReadOptions {
  signal: AbortSignal
  onProgress?: ((bytes: number) => void) | undefined
  onWaiting?: (waiting: boolean) => void
}

/** Receives verified plaintext; everything written is discarded unless complete is called. */
export interface ByteSink {
  write: (plaintext: Bytes) => void | Promise<void>
  complete: () => void | Promise<void>
  abort: (reason: unknown) => void | Promise<void>
}

/** Decrypts into the sink, which completes only after every check of the protocol has passed. */
export async function readContent(file: RemoteFile, sink: ContentSink, options: ReadOptions): Promise<Manifest> {
  const { onProgress, onWaiting } = options
  const stop = new AbortController()
  const signal = AbortSignal.any([options.signal, stop.signal])
  const ahead = new Map<number, Promise<Bytes>>()
  const fetchAhead = (index: number) => {
    let chunk = ahead.get(index)
    if (!chunk) {
      chunk = withRetry(() => file.fetchChunk(index, signal), { signal, ...(onWaiting && { onWaiting }) })
      chunk.catch(() => undefined)
      ahead.set(index, chunk)
    }
    return chunk
  }
  let done = 0
  try {
    return await decryptContent(
      await file.openKey(),
      file.content,
      (index) => {
        const last = Math.min(index + CHUNKS_AHEAD, file.content.chunkCount)
        for (let next = index; next < last; next++) void fetchAhead(next)
        const chunk = fetchAhead(index)
        ahead.delete(index)
        return chunk
      },
      {
        write: async (plaintext, index) => {
          const part = withoutPadding(file, plaintext, done)
          await sink.write(part, index)
          done += part.length
          onProgress?.(done)
        },
        complete: (manifest) => sink.complete(manifest),
        abort: (reason) => sink.abort(reason),
      },
      signal,
    )
  } finally {
    stop.abort()
  }
}

/** Reads one authenticated chunk for a partial preview; never offer the result as a file. */
export async function readFirstChunk(file: RemoteFile, signal: AbortSignal): Promise<Bytes> {
  const key = await file.openKey()
  const manifest = await openManifest(key, file.content)
  if (manifest.chunkCount === 0) return new Uint8Array(0)
  const record = await withRetry(() => file.fetchChunk(0, signal), { signal })
  return withoutPadding(file, await decryptChunk(key, manifest, 0, record), 0)
}

export class ContentTooLargeError extends Error {
  override name = 'ContentTooLargeError'
}

/** Collects what the reader passes on in a Blob of the given type. */
export async function collectBlob(read: (sink: ByteSink) => Promise<unknown>, type: string, maxBytes: number): Promise<Blob> {
  let parts: Blob[] = []
  let size = 0
  const result: { blob: Blob | null } = { blob: null }
  await read({
    write: (plaintext) => {
      size += plaintext.length
      if (size > maxBytes) throw new ContentTooLargeError('The content is larger than expected.')
      // Browsers can move blobs to disk, unlike typed arrays.
      parts.push(new Blob([plaintext]))
    },
    complete: () => {
      result.blob = new Blob(parts, { type })
    },
    abort: () => {
      parts = []
    },
  })
  if (!result.blob) throw new Error('The content was not completed')
  return result.blob
}

export const readBlob = (file: RemoteFile, type: string, maxBytes: number, options: ReadOptions): Promise<Blob> =>
  collectBlob((sink) => readContent(file, sink, options), type, maxBytes)
