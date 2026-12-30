import { describe, expect, it } from 'vitest'
import { fromBase64Url, toBase64Url, type Bytes } from './bytes'
import { newId } from './contexts'
import { DecryptionError, PasswordError } from './errors'
import { generateContentKey, generateSafeKey, generateVaultKey } from './keys'
import {
  openSafeHeader,
  openSafeIndex,
  openSafeKey,
  resealSafeHeader,
  SAFE_BLOCK_SIZE,
  safeBlockId,
  safeBlockIds,
  SafeFullError,
  safeLayout,
  sealSafeHeader,
  sealSafeIndex,
  sealSafeKey,
} from './safe'

const PASSWORD = 'correct horse battery'
const OVERHEAD = 30
const scope = { userId: newId(), safeId: newId() }

function flip(bytes: Bytes, index: number): Bytes {
  const copy = bytes.slice()
  copy[index] = (copy[index] ?? 0) ^ 1
  return copy
}

describe('header', () => {
  it('needs the account key and the password, and survives a new account key', async () => {
    const [vault, next, key] = [generateVaultKey(), generateVaultKey(), generateSafeKey()]
    const sealed = await sealSafeHeader(vault, { name: 'Private', ...(await sealSafeKey(PASSWORD, key, scope)) }, scope)
    const moved = await resealSafeHeader(vault, next, sealed, scope)
    await expect(openSafeHeader(vault, moved, scope)).rejects.toThrow(DecryptionError)
    const header = await openSafeHeader(next, moved, scope)
    expect(header.name).toBe('Private')
    expect(header.kdf.m).toBe(131072)
    expect(await openSafeKey(PASSWORD, header, scope)).toEqual(key)
    await expect(openSafeKey(`${PASSWORD}!`, header, scope)).rejects.toThrow(DecryptionError)
    await expect(openSafeKey(PASSWORD, header, { ...scope, safeId: newId() })).rejects.toThrow(DecryptionError)
  })

  it('has the same length for every name and belongs to one safe', async () => {
    const vault = generateVaultKey()
    const kdf = { alg: 'argon2id', m: 131072, t: 3, p: 1, salt: toBase64Url(new Uint8Array(16)) } as const
    const seal = (name: string) => sealSafeHeader(vault, { name, kdf, keyEnvelope: new Uint8Array(62) }, scope)
    const [short, long] = await Promise.all([seal('a'), seal('\u0001'.repeat(255))])
    expect([short.length, long.length]).toEqual([2048 + OVERHEAD, 2048 + OVERHEAD])
    await expect(openSafeHeader(vault, short, { ...scope, userId: newId() })).rejects.toThrow(DecryptionError)
    await expect(openSafeHeader(vault, flip(short, 100), scope)).rejects.toThrow(DecryptionError)
  })

  it('refuses a short password', async () => {
    await expect(sealSafeKey('short', generateSafeKey(), scope)).rejects.toThrow(PasswordError)
  })
})

describe('index', () => {
  const { safeId } = scope

  it('is padded in steps that double', async () => {
    const key = generateSafeKey()
    const sizes = await Promise.all([0, 60_000, 65_536, 300_000].map(async (length) => (await sealSafeIndex(key, safeId, 1, { x: 'a'.repeat(length) })).length))
    expect(sizes).toEqual([65536, 65536, 131072, 524288].map((size) => size + OVERHEAD))
    await expect(sealSafeIndex(key, safeId, 1, { x: 'a'.repeat(16 * 1024 * 1024) })).rejects.toThrow(SafeFullError)
  })

  it('opens only unchanged and as the revision that it was saved as', async () => {
    const key = generateSafeKey()
    const sealed = await sealSafeIndex(key, safeId, 7, { entries: ['ä'] })
    expect(await openSafeIndex(key, safeId, 7, sealed)).toMatchObject({ entries: ['ä'] })
    await expect(openSafeIndex(key, safeId, 8, sealed)).rejects.toThrow(DecryptionError)
    await expect(openSafeIndex(key, newId(), 7, sealed)).rejects.toThrow(DecryptionError)
    await expect(openSafeIndex(key, safeId, 7, flip(sealed, 5000))).rejects.toThrow(DecryptionError)
    await expect(openSafeIndex(generateSafeKey(), safeId, 7, sealed)).rejects.toThrow(DecryptionError)
  })
})

describe('blocks', () => {
  it.each([
    [0, 1],
    [1, 1],
    [SAFE_BLOCK_SIZE, 1],
    [SAFE_BLOCK_SIZE + 1, 2],
  ])('stores %i bytes in %i full blocks', async (size, count) => {
    const layout = safeLayout(newId(), size)
    expect([layout.chunkCount, layout.plaintextSize]).toEqual([count, count * SAFE_BLOCK_SIZE])
    expect(await safeBlockIds(generateContentKey(), size)).toHaveLength(count)
  })

  it('have stable IDs that differ between files and positions', async () => {
    const [a, b] = [generateContentKey(), generateContentKey()]
    const ids = await Promise.all([safeBlockId(a, 0), safeBlockId(a, 1), safeBlockId(b, 0)])
    expect(new Set(ids).size).toBe(3)
    ids.forEach((id) => expect(id).toMatch(/^[0-9a-f]{32}$/))
    expect(await safeBlockId(a, 0)).toBe(ids[0])
    // Pins the format, because other IDs would make stored files unreachable.
    const fixed = fromBase64Url('AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE') as typeof a
    expect(await safeBlockId(fixed, 0)).toMatchInlineSnapshot(`"1c261b0c5799d0f4cccf7e7c8be00677"`)
  })
})
