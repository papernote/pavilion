import { describe, expect, it, vi } from 'vitest'
import { concat, fromHex, randomBytes, sha256, utf8, type Bytes } from './bytes'
import {
  contentLayout,
  chunkRange,
  decryptContent,
  encryptChunk,
  encryptedSize,
  recordsRoot,
  sealManifest,
  type ContentSink,
} from './content'
import { newId } from './contexts'
import { sealEnvelope } from './envelope'
import {
  DecryptionError,
  FormatError,
  IntegrityError,
  UnsupportedAlgorithmError,
  UnsupportedVersionError,
} from './errors'
import { generateContentKey, importAesKey } from './keys'

const CHUNK = 65536

async function encrypt(size: number) {
  const key = generateContentKey()
  const plaintext = new Uint8Array(size).map((_, i) => i % 251)
  const layout = contentLayout(newId(), size, CHUNK)
  const chunks = await Promise.all(
    Array.from({ length: layout.chunkCount }, (_, index) => {
      const { start, end } = chunkRange(layout, index)
      return encryptChunk(key, layout, index, plaintext.slice(start, end))
    }),
  )
  const { envelope, root } = await sealManifest(key, layout, chunks.map((chunk) => chunk.hash))
  const content = {
    contentId: layout.contentId,
    manifestEnvelope: envelope,
    chunkSize: CHUNK,
    chunkCount: layout.chunkCount,
  }
  return { key, plaintext, layout, content, root, records: chunks.map((chunk) => chunk.record) }
}

function collect() {
  const parts: Bytes[] = []
  const sink = {
    write: vi.fn<ContentSink['write']>((part) => void parts.push(part)),
    complete: vi.fn<ContentSink['complete']>(),
    abort: vi.fn<ContentSink['abort']>(),
  }
  return { parts, sink }
}

const from = (records: (Bytes | undefined)[]) => (index: number) => {
  const record = records[index]
  return record ? Promise.resolve(record) : Promise.reject(new Error('missing chunk'))
}

describe('chunked content', () => {
  it.each([0, 1, CHUNK - 1, CHUNK, CHUNK + 1, 3 * CHUNK])('round trips %i bytes', async (size) => {
    const file = await encrypt(size)
    const { parts, sink } = collect()
    await decryptContent(file.key, file.content, from(file.records), sink)
    expect(concat(...parts)).toEqual(file.plaintext)
    expect(sink.complete).toHaveBeenCalledOnce()
    expect(sink.abort).not.toHaveBeenCalled()
    expect(concat(...file.records)).toHaveLength(encryptedSize(file.layout))
  })

  it('uses SHA-256 of nothing as the root of an empty file', async () => {
    expect(await recordsRoot([])).toEqual(await sha256(new Uint8Array(0)))
  })

  it('never completes when chunks are missing, reordered, duplicated or changed', async () => {
    const file = await encrypt(2 * CHUNK + 5)
    const [a, b, c] = file.records as [Bytes, Bytes, Bytes]
    const changed = b.slice()
    changed[40] = (changed[40] ?? 0) ^ 1
    for (const records of [[a, b], [b, a, c], [a, a, c], [a, changed, c], [a, b, c.slice(1)]]) {
      const { sink } = collect()
      await expect(decryptContent(file.key, file.content, from(records), sink)).rejects.toThrow()
      expect(sink.complete).not.toHaveBeenCalled()
      expect(sink.abort).toHaveBeenCalledOnce()
    }
  })

  it('detects a validly encrypted replacement chunk through the root', async () => {
    const file = await encrypt(2 * CHUNK)
    const replacement = await encryptChunk(file.key, file.layout, 1, new Uint8Array(CHUNK))
    const { parts, sink } = collect()
    const records = [file.records[0], replacement.record]
    await expect(
      decryptContent(file.key, file.content, from(records), sink),
    ).rejects.toThrow(IntegrityError)
    expect(parts).toHaveLength(2)
    expect(sink.complete).not.toHaveBeenCalled()
  })

  it('stops when aborted', async () => {
    const file = await encrypt(CHUNK * 2)
    const controller = new AbortController()
    const { sink } = collect()
    sink.write.mockImplementation(() => controller.abort())
    await expect(
      decryptContent(file.key, file.content, from(file.records), sink, controller.signal),
    ).rejects.toThrow()
    expect(sink.write).toHaveBeenCalledOnce()
    expect(sink.complete).not.toHaveBeenCalled()
  })

  it('rejects a server layout that differs from the manifest', async () => {
    const file = await encrypt(CHUNK * 2)
    for (const change of [{ chunkCount: 1 }, { chunkSize: CHUNK * 2 }, { contentId: newId() }]) {
      const { sink } = collect()
      const error = 'contentId' in change ? DecryptionError : IntegrityError
      await expect(
        decryptContent(file.key, { ...file.content, ...change }, from(file.records), sink),
      ).rejects.toThrow(error)
    }
  })

  it('rejects authenticated but invalid manifests', async () => {
    const key = generateContentKey()
    const contentId = newId()
    const manifest = new DataView(new ArrayBuffer(56))
    const bytes = new Uint8Array(manifest.buffer)
    const reset = () => {
      bytes.set(utf8('PVM1'))
      bytes.set([1, 1, 0, 0], 4)
      manifest.setUint32(8, CHUNK)
      manifest.setUint32(12, 1)
      manifest.setBigUint64(16, 1n)
    }
    const cases: [() => void, typeof FormatError][] = [
      [() => bytes.set([0]), FormatError],
      [() => bytes.set([2], 4), UnsupportedVersionError],
      [() => bytes.set([2], 5), UnsupportedAlgorithmError],
      [() => bytes.set([1], 7), FormatError],
      [() => manifest.setUint32(8, CHUNK + 1), FormatError],
      [() => manifest.setUint32(8, CHUNK / 2), FormatError],
      [() => manifest.setUint32(12, 2), FormatError],
      [() => manifest.setBigUint64(16, 0n), FormatError],
      [() => manifest.setBigUint64(16, 2n ** 64n - 1n), FormatError],
    ]
    const aad = concat(utf8('PVM1'), Uint8Array.of(1), fromHex(contentId))
    for (const [mutate, error] of cases) {
      reset()
      mutate()
      const manifestEnvelope = await sealEnvelope(await importAesKey(key), aad, bytes)
      const { sink } = collect()
      await expect(
        decryptContent(key, { contentId, manifestEnvelope, chunkSize: CHUNK, chunkCount: 1 }, from([]), sink),
      ).rejects.toThrow(error)
      expect(sink.write).not.toHaveBeenCalled()
    }
  })

  it('validates layouts and chunk lengths', async () => {
    for (const size of [0, 1000, CHUNK + 1, CHUNK / 2, 2 ** 25, NaN]) {
      expect(() => contentLayout(newId(), 1, size)).toThrow(FormatError)
    }
    expect(contentLayout(newId(), CHUNK * 1048576, CHUNK).chunkCount).toBe(1048576)
    expect(() => contentLayout(newId(), CHUNK * 1048576 + 1, CHUNK)).toThrow(FormatError)
    const layout = contentLayout(newId(), 10, CHUNK)
    const key = generateContentKey()
    await expect(encryptChunk(key, layout, 0, randomBytes(9))).rejects.toThrow(FormatError)
    await expect(encryptChunk(key, layout, 1, randomBytes(1))).rejects.toThrow(FormatError)
  })
})
