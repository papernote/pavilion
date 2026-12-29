import { utf8, type Bytes } from './bytes'
import { FormatError, UnsupportedVersionError } from './errors'

const BLOCK = 256
const KNOWN_FIELDS = new Set(['v', 'name', 'mime', 'size', 'modified', 'description'])

export interface NodeMetadata {
  name: string
  mime?: string
  size?: number
  modified?: number
  description?: string
  /** Raw JSON of fields written by newer clients. */
  unknownFields?: ReadonlyMap<string, string>
}

export function isValidName(name: string): boolean {
  if (/\p{Surrogate}/u.test(name)) return false
  const length = Array.from(name).length
  return length >= 1 && length <= 255
}

function replaceLoneSurrogates(text: string): string {
  return text.replace(/\p{Surrogate}/gu, '\uFFFD')
}

function assertWellFormed(text: string | undefined, field: string): void {
  if (text !== undefined && /\p{Surrogate}/u.test(text)) {
    throw new FormatError(`Invalid metadata field ${field}`)
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function optionalString(value: unknown, field: string): string | undefined {
  if (value === undefined) return value
  if (typeof value === 'string') return replaceLoneSurrogates(value)
  throw new FormatError(`Invalid metadata field ${field}`)
}

function optionalInteger(value: unknown, field: string): number | undefined {
  if (value === undefined || (typeof value === 'number' && Number.isSafeInteger(value))) {
    return value
  }
  throw new FormatError(`Invalid metadata field ${field}`)
}

// Slices the source text because JSON.parse would round large numbers in unknown fields.
function rawFields(json: string): Map<string, string> {
  const fields = new Map<string, string>()
  let depth = 0
  let key: string | null = null
  let start = 0
  for (const match of json.matchAll(/"(?:[^"\\]|\\.)*"|[{}[\],:]|[^\s{}[\],:"]+/g)) {
    const [token] = match
    if (depth === 1 && (token === ',' || token === '}')) {
      if (key !== null) fields.set(key, json.slice(start, match.index).trim())
      key = null
    } else if (depth === 1 && key === null) {
      key = JSON.parse(token) as string
    } else if (depth === 1 && token === ':') {
      start = match.index + 1
    }
    if (token === '{' || token === '[') depth++
    if (token === '}' || token === ']') depth--
  }
  return fields
}

export function encodeMetadata(metadata: NodeMetadata): Bytes {
  const { name, mime, size, modified, description, unknownFields } = metadata
  if (!isValidName(name)) throw new FormatError('Invalid name')
  assertWellFormed(mime, 'mime')
  assertWellFormed(description, 'description')
  optionalInteger(modified, 'modified')
  if ((optionalInteger(size, 'size') ?? 0) < 0) throw new FormatError('Invalid metadata field size')
  const known = JSON.stringify({ v: 1, name, mime, size, modified, description })
  const extra = Array.from(unknownFields ?? [])
    .filter(([key]) => !KNOWN_FIELDS.has(key))
    .map(([key, raw]) => `,${JSON.stringify(key)}:${raw}`)
  const json = utf8(`${known.slice(0, -1)}${extra.join('')}}`)
  const padded = new Uint8Array(Math.ceil(json.length / BLOCK) * BLOCK).fill(0x20)
  padded.set(json)
  return padded
}

export function decodeMetadata(plaintext: Bytes): NodeMetadata {
  let text: string
  let value: unknown
  try {
    text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(plaintext)
    value = JSON.parse(text)
  } catch {
    throw new FormatError('Metadata is not valid UTF-8 JSON')
  }
  if (!isRecord(value) || typeof value.v !== 'number') throw new FormatError('Invalid metadata')
  if (value.v !== 1) throw new UnsupportedVersionError(`Unsupported metadata version ${value.v}`)
  const name = optionalString(value.name, 'name')
  if (name === undefined || !isValidName(name)) throw new FormatError('Invalid name in metadata')
  const metadata: NodeMetadata = { name }
  const mime = optionalString(value.mime, 'mime')
  const size = optionalInteger(value.size, 'size')
  const modified = optionalInteger(value.modified, 'modified')
  const description = optionalString(value.description, 'description')
  if (size !== undefined && size < 0) throw new FormatError('Invalid metadata field size')
  if (mime !== undefined) metadata.mime = mime
  if (size !== undefined) metadata.size = size
  if (modified !== undefined) metadata.modified = modified
  if (description !== undefined) metadata.description = description
  const unknown = Array.from(rawFields(text)).filter(([key]) => !KNOWN_FIELDS.has(key))
  if (unknown.length > 0) metadata.unknownFields = new Map(unknown)
  return metadata
}
