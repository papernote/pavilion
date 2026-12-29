import { describe, expect, it } from 'vitest'
import type { Bytes } from '@/services/crypto'
import { createZip, type ZipEntry } from './zip'

const GIB = 1024 ** 3
const signatures = (bytes: Bytes) => {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.length)
  const found: Record<number, number> = {}
  for (let at = 0; at + 4 <= bytes.length; at++) {
    const value = view.getUint32(at, true)
    found[value] ??= at
  }
  return { view, at: (signature: number) => found[signature] ?? -1 }
}

/** Writes only the headers, because the contents of huge files are not kept. */
async function headers(entries: ZipEntry[]) {
  const zip = createZip(entries)
  const parts: Bytes[] = []
  let size = 0
  await zip.writeTo((part) => {
    size += part.length
    if (part.length < 1024 * 1024) parts.push(part.slice())
    return Promise.resolve()
  })
  return { planned: zip.size, size, last: signatures(parts.at(-1) as Bytes), first: signatures(parts[0] as Bytes) }
}

describe('zip', () => {
  it('uses Zip64 for files and offsets above 4 GiB', async () => {
    const block: Bytes = new Uint8Array(256 * 1024 * 1024)
    const size = 4 * GIB
    const { planned, size: written, first, last } = await headers([
      {
        path: 'huge.bin',
        size,
        modified: 0,
        read: async (write) => {
          for (let done = 0; done < size; done += block.length) await write(block)
        },
      },
      { path: 'after/', size: 0, modified: 0, read: null },
    ])
    expect(written).toBe(planned)
    expect(first.view.getUint32(18, true)).toBe(0xffffffff)
    const entry = last.at(0x02014b50)
    const extra = entry + 46 + 'huge.bin'.length
    expect(last.view.getUint16(extra, true)).toBe(1)
    expect(Number(last.view.getBigUint64(extra + 4, true))).toBe(size)
    const end = last.at(0x06064b50)
    expect(Number(last.view.getBigUint64(end + 32, true))).toBe(2)
    expect(Number(last.view.getBigUint64(last.at(0x07064b50) + 8, true)) + last.view.byteLength - end).toBe(planned)
  }, 120_000)

  it('refuses a file that is shorter than planned', async () => {
    const zip = createZip([{ path: 'a', size: 2, modified: 0, read: (write) => write(new Uint8Array(1)) }])
    await expect(zip.writeTo(() => Promise.resolve())).rejects.toThrow('expected size')
  })
})
