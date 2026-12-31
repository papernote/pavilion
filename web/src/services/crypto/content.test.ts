import { describe, expect, it, vi } from 'vitest'
import { concat, randomBytes, type Bytes } from './bytes'
import {
  contentLayout,
  chunkRange,
  decryptContent,
  encryptChunk,
  encryptedSize,
  sealManifest,
  type ContentSink,
} from './content'
import { newId } from './contexts'
import { FormatError } from './errors'
import { generateContentKey } from './keys'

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
