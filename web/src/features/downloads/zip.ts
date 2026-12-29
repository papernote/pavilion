import { createCRC32 } from 'hash-wasm'
import type { Bytes } from '@/services/crypto'

export interface ZipEntry {
  /** Separated by slashes; folders end with one. */
  path: string
  size: number
  modified: number
  /** Passes on exactly `size` bytes; null for folders. */
  read: ((write: (part: Bytes) => Promise<void>) => Promise<void>) | null
}

interface PlacedEntry {
  name: Bytes
  size: number
  time: number
  offset: number
  isFolder: boolean
  read: ZipEntry['read']
}

export interface Zip {
  /** The exact size of the finished archive. */
  size: number
  writeTo: (write: (part: Bytes) => Promise<void>) => Promise<void>
}

const MAX16 = 0xffff
const MAX32 = 0xffffffff
const UTF8 = 0x0800
const SIZES_FOLLOW = 0x0008
const VERSION = 20
const VERSION_64 = 45

type Field = readonly [width: 2 | 4 | 8, value: number]

function pack(...fields: Field[]): Bytes {
  const bytes = new Uint8Array(fields.reduce((sum, [width]) => sum + width, 0))
  const view = new DataView(bytes.buffer)
  let at = 0
  for (const [width, value] of fields) {
    if (width === 2) view.setUint16(at, value, true)
    else if (width === 4) view.setUint32(at, value, true)
    else view.setBigUint64(at, BigInt(value), true)
    at += width
  }
  return bytes
}

function join(parts: readonly Bytes[]): Bytes {
  const bytes = new Uint8Array(parts.reduce((sum, part) => sum + part.length, 0))
  let at = 0
  for (const part of parts) {
    bytes.set(part, at)
    at += part.length
  }
  return bytes
}

/** The local time in the MS-DOS format, which covers the years 1980 to 2107. */
function dosTime(modified: number): number {
  const date = new Date(modified)
  const year = date.getFullYear()
  if (!(year >= 1980 && year <= 2107)) return (1 << 21) | (1 << 16)
  const day = ((year - 1980) << 9) | ((date.getMonth() + 1) << 5) | date.getDate()
  const time = (date.getHours() << 11) | (date.getMinutes() << 5) | (date.getSeconds() >> 1)
  return ((day << 16) | time) >>> 0
}

const isLarge = (size: number) => size >= MAX32
const versionOf = (size: number) => (isLarge(size) ? VERSION_64 : VERSION)
const flagsOf = (isFolder: boolean) => (isFolder ? UTF8 : UTF8 | SIZES_FOLLOW)

function localHeader({ name, size, time, isFolder }: Omit<PlacedEntry, 'offset' | 'read'>): Bytes {
  const extra = isLarge(size) ? pack([2, 1], [2, 16], [8, 0], [8, 0]) : new Uint8Array(0)
  const shown = isLarge(size) ? MAX32 : 0
  const header = pack(
    [4, 0x04034b50], [2, versionOf(size)], [2, flagsOf(isFolder)], [2, 0], [4, time],
    [4, 0], [4, shown], [4, shown], [2, name.length], [2, extra.length],
  )
  return join([header, name, extra])
}

function descriptor(size: number, crc: number): Bytes {
  const width = isLarge(size) ? 8 : 4
  return pack([4, 0x08074b50], [4, crc], [width, size], [width, size])
}

function directoryEntry({ name, size, time, offset, isFolder }: PlacedEntry, crc: number): Bytes {
  const long: Field[] = [...(isLarge(size) ? ([[8, size], [8, size]] as const) : []), ...(offset >= MAX32 ? ([[8, offset]] as const) : [])]
  const extra = long.length > 0 ? pack([2, 1], [2, long.length * 8], ...long) : new Uint8Array(0)
  const shown = Math.min(size, MAX32)
  const header = pack(
    [4, 0x02014b50], [2, VERSION_64], [2, long.length > 0 ? VERSION_64 : VERSION], [2, flagsOf(isFolder)], [2, 0], [4, time],
    [4, crc], [4, shown], [4, shown], [2, name.length], [2, extra.length], [2, 0], [2, 0], [2, 0],
    [4, isFolder ? 0x10 : 0], [4, Math.min(offset, MAX32)],
  )
  return join([header, name, extra])
}

function endOfDirectory(count: number, size: number, offset: number): Bytes {
  const end = pack(
    [4, 0x06054b50], [2, 0], [2, 0], [2, Math.min(count, MAX16)], [2, Math.min(count, MAX16)],
    [4, Math.min(size, MAX32)], [4, Math.min(offset, MAX32)], [2, 0],
  )
  if (count < MAX16 && size < MAX32 && offset < MAX32) return end
  const end64 = pack(
    [4, 0x06064b50], [8, 44], [2, VERSION_64], [2, VERSION_64], [4, 0], [4, 0], [8, count], [8, count], [8, size], [8, offset],
  )
  return join([end64, pack([4, 0x07064b50], [4, 0], [8, offset + size], [4, 1]), end])
}

/** Plans an uncompressed ZIP archive that can be written in one pass; sizes above 4 GiB use Zip64. */
export function createZip(entries: readonly ZipEntry[]): Zip {
  const encoder = new TextEncoder()
  const placed: PlacedEntry[] = []
  let offset = 0
  for (const { path, size, modified, read } of entries) {
    const name = encoder.encode(path)
    if (name.length > MAX16) throw new RangeError('The path is too long for a ZIP archive')
    const entry = { name, size, time: dosTime(modified), offset, isFolder: read === null, read }
    placed.push(entry)
    offset += localHeader(entry).length + (read ? size + descriptor(size, 0).length : 0)
  }
  const directory = (crcs: readonly number[]) => {
    const records = join(placed.map((entry, index) => directoryEntry(entry, crcs[index] ?? 0)))
    return join([records, endOfDirectory(placed.length, records.length, offset)])
  }

  return {
    size: offset + directory([]).length,
    writeTo: async (write) => {
      const hasher = await createCRC32()
      const crcs: number[] = []
      for (const entry of placed) {
        await write(localHeader(entry))
        if (!entry.read) {
          crcs.push(0)
          continue
        }
        hasher.init()
        let written = 0
        await entry.read(async (part) => {
          hasher.update(part)
          written += part.length
          await write(part)
        })
        if (written !== entry.size) throw new Error('A file does not have the expected size')
        const crc = parseInt(hasher.digest('hex'), 16)
        crcs.push(crc)
        await write(descriptor(entry.size, crc))
      }
      await write(directory(crcs))
    },
  }
}
