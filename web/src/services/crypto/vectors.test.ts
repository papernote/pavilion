import { describe, expect, it, vi } from 'vitest'
import vectorsJson from '../../../../protocol/file-format/vectors.json?raw'
import { concat, fromBase64Url, sha256, toBase64Url, utf8, type Bytes } from './bytes'
import { accountFingerprint } from './codes'
import {
  chunkRange,
  contentLayout,
  decryptContent,
  encryptChunk,
  openManifest,
  sealManifest,
  type EncryptedChunk,
} from './content'
import { openEnvelope, sealEnvelope } from './envelope'
import { CryptoError, KdfParametersError, UnsupportedVersionError } from './errors'
import { openHpke, sealHpke } from './hpke'
import { importAccountKeyPair } from './keyPairs'
import {
  assertKeyLength,
  deriveAccountWrapKey,
  deriveAuthKey,
  deriveLinkPasswordProof,
  deriveLinkPasswordWrapKey,
  deriveLinkWrapKey,
  deriveNodeWrapKey,
  derivePasswordWrapKey,
  deriveRecoveryAuth,
  deriveRecoveryWrapKey,
  deriveShareOwnerWrapKey,
  importAesKey,
} from './keys'
import { decodeMetadata, encodeMetadata } from './metadata'
import { deriveMaster } from './password'
import { formatRecoveryKey, parseRecoveryKey } from './recoveryKey'
import {
  buildContext,
  deviceFromPrivateKey,
  MemorySink,
  patternBytes,
  type ContentVector,
  type Vectors,
} from './testing/vectors'

const vectors = JSON.parse(vectorsJson) as Vectors
const b64 = fromBase64Url

async function withNonce<T>(nonce: string, work: () => Promise<T>): Promise<T> {
  const spy = vi.spyOn(crypto, 'getRandomValues').mockImplementation((target) => {
    ;(target as unknown as Bytes).set(b64(nonce))
    return target
  })
  try {
    return await work()
  } finally {
    spy.mockRestore()
  }
}

async function expectRejection(work: () => unknown, error: string) {
  const reason: unknown = await Promise.resolve()
    .then(work)
    .then(
      () => new Error('Accepted invalid input'),
      (caught: unknown) => caught,
    )
  expect(reason).toBeInstanceOf(CryptoError)
  expect(reason instanceof UnsupportedVersionError).toBe(error === 'unsupported_version')
}

it('has the expected format and no empty list', () => {
  expect(vectors).toMatchObject({ format: 'pavilion-vectors', version: 1 })
  for (const list of Object.values(vectors)) {
    if (Array.isArray(list)) expect(list.length).toBeGreaterThan(0)
  }
})

describe('passwords', () => {
  it.each(vectors.passwords)('$name', async ({ password, salt, m, t, p, master }) => {
    const derived = await deriveMaster(password, { alg: 'argon2id', salt, m, t, p })
    expect(toBase64Url(derived)).toBe(master)
  })

  const invalid = vectors.password_params.filter((entry) => !entry.valid)
  it.each(invalid)('refuses parameters: $name', async ({ salt_size, m, t, p }) => {
    const salt = toBase64Url(new Uint8Array(salt_size))
    await expect(
      deriveMaster('fake password', { alg: 'argon2id', salt, m, t, p }),
    ).rejects.toThrow(KdfParametersError)
  })

  const valid = vectors.password_params.filter((entry) => entry.valid)
  it.each(valid)('accepts parameters: $name', { timeout: 60000 }, async ({ salt_size, m, t, p }) => {
    const salt = toBase64Url(new Uint8Array(salt_size))
    const kdf = { alg: 'argon2id' as const, salt, m, t, p }
    expect(await deriveMaster('fake password', kdf)).toHaveLength(32)
  })
})

describe('recovery keys', () => {
  it.each(vectors.recovery_keys)('$name', ({ input, key, display }) => {
    expect(toBase64Url(parseRecoveryKey(input))).toBe(key)
    expect(formatRecoveryKey(b64(key))).toBe(display)
  })

  it.each(vectors.recovery_keys_invalid)('rejects: $name', async ({ input }) => {
    await expectRejection(() => parseRecoveryKey(input), 'malformed')
  })
})

describe('derived keys', () => {
  const secrets = new Map([
    ['auth', deriveAuthKey],
    ['recovery_auth', deriveRecoveryAuth],
    ['link_password_proof', deriveLinkPasswordProof],
  ])
  const wrapKeys = new Map<string, (input: Bytes) => Promise<CryptoKey>>([
    ['password_wrap', derivePasswordWrapKey],
    ['recovery_wrap', deriveRecoveryWrapKey],
    ['node_wrap', (input) => deriveNodeWrapKey(assertKeyLength(input))],
    ['account_wrap', (input) => deriveAccountWrapKey(assertKeyLength(input))],
    ['link_wrap', (input) => deriveLinkWrapKey(assertKeyLength(input))],
    ['link_password_wrap', deriveLinkPasswordWrapKey],
    ['share_owner_wrap', (input) => deriveShareOwnerWrapKey(assertKeyLength(input))],
  ])

  it('covers every key', () => {
    expect(vectors.derived_keys.map(({ name }) => name).sort()).toEqual(
      [...secrets.keys(), ...wrapKeys.keys()].sort(),
    )
  })

  it.each(vectors.derived_keys)('$name', async ({ name, input, output }) => {
    const deriveSecret = secrets.get(name)
    if (deriveSecret) {
      expect(toBase64Url(await deriveSecret(b64(input)))).toBe(output)
      return
    }
    // Wrap keys are not extractable, so equality is shown by opening with the expected key.
    const derived = await wrapKeys.get(name)?.(b64(input))
    if (!derived) throw new Error(`Unknown key ${name}`)
    const envelope = await sealEnvelope(derived, utf8(name), utf8('probe'))
    const expected = await importAesKey(assertKeyLength(b64(output)))
    const opened = await openEnvelope(expected, utf8(name), envelope)
    expect(toBase64Url(opened)).toBe(toBase64Url(utf8('probe')))
  })
})

describe('private keys', () => {
  it.each(vectors.private_keys)('$name', async ({ private_key, valid, public_key }) => {
    if (valid) {
      expect(toBase64Url((await importAccountKeyPair(b64(private_key))).publicKey)).toBe(public_key)
    } else {
      await expectRejection(() => importAccountKeyPair(b64(private_key)), 'malformed')
    }
  })
})

describe('symmetric envelopes', () => {
  it.each(vectors.envelopes)('$name', async (entry) => {
    const context = buildContext(entry.context_args)
    expect(context).toBe(entry.context)
    const key = await importAesKey(assertKeyLength(b64(entry.key)))
    const open = () => openEnvelope(key, utf8(context), b64(entry.envelope))
    if (entry.error !== undefined) {
      await expectRejection(open, entry.error)
      return
    }
    const { nonce, plaintext } = entry
    if (nonce === undefined || plaintext === undefined) throw new Error('Incomplete vector')
    expect(toBase64Url(await open())).toBe(plaintext)
    const sealed = await withNonce(nonce, () => sealEnvelope(key, utf8(context), b64(plaintext)))
    expect(toBase64Url(sealed)).toBe(entry.envelope)
  })
})

describe('HPKE envelopes', () => {
  it.each(vectors.hpke)('$name', async (entry) => {
    const context = buildContext(entry.context_args)
    expect(context).toBe(entry.context)
    const recipient = await deviceFromPrivateKey(entry.recipient_private)
    expect(toBase64Url(recipient.publicKey)).toBe(entry.recipient_public)
    const open = (envelope: Bytes) =>
      openHpke(recipient, b64(entry.sender_public), context, envelope)
    if (entry.error !== undefined) {
      await expectRejection(() => open(b64(entry.envelope)), entry.error)
      return
    }
    const { plaintext, sender_private } = entry
    if (plaintext === undefined || sender_private === undefined) {
      throw new Error('Incomplete vector')
    }
    expect(toBase64Url(await open(b64(entry.envelope)))).toBe(plaintext)
    const sender = await importAccountKeyPair(b64(sender_private))
    expect(toBase64Url(sender.publicKey)).toBe(entry.sender_public)
    const sealed = await sealHpke(sender, recipient.publicKey, context, b64(plaintext))
    expect(toBase64Url(await open(sealed))).toBe(plaintext)
  })
})

describe('metadata', () => {
  const parse = (bytes: Bytes) =>
    JSON.parse(new TextDecoder().decode(bytes)) as Record<string, unknown>

  it.each(vectors.metadata)('$name', async ({ plaintext, fields, unknown, error }) => {
    if (error !== undefined) {
      await expectRejection(() => decodeMetadata(b64(plaintext)), error)
      return
    }
    const { unknownFields, ...known } = decodeMetadata(b64(plaintext))
    expect(known).toEqual(fields)
    const decodedUnknown = Array.from(unknownFields ?? [], ([key, raw]) => [
      key,
      JSON.parse(raw) as unknown,
    ])
    expect(Object.fromEntries(decodedUnknown)).toEqual(unknown ?? {})
    const rewritten = encodeMetadata(decodeMetadata(b64(plaintext)))
    expect(parse(rewritten)).toEqual(parse(b64(plaintext)))
    expect(rewritten.length % 256).toBe(0)
    if (!unknown) expect(rewritten).toHaveLength(b64(plaintext).length)
  })
})

describe('codes', () => {
  it.each(vectors.codes)('$kind', async (entry) => {
    expect(await accountFingerprint(entry.user_id, b64(entry.account_public_key))).toBe(entry.code)
  })
})

async function rebuild(entry: ContentVector) {
  const plaintext = patternBytes(entry.plaintext_size)
  const layout = contentLayout(entry.content_id, entry.plaintext_size, entry.chunk_size)
  const key = assertKeyLength(b64(entry.content_key))
  const encrypt = (index: number, nonce: string) => {
    const { start, end } = chunkRange(layout, index)
    return withNonce(nonce, () => encryptChunk(key, layout, index, plaintext.slice(start, end)))
  }
  const chunks: EncryptedChunk[] = []
  for (const { index, nonce } of entry.records) chunks.push(await encrypt(index, nonce))
  const content = {
    contentId: entry.content_id,
    manifestEnvelope: b64(entry.manifest),
    chunkSize: entry.chunk_size,
    chunkCount: entry.chunk_count,
  }
  return { plaintext, layout, key, encrypt, chunks, content }
}

const serve = (records: Bytes[]) => (index: number) => {
  const record = records[index]
  return record ? Promise.resolve(record) : Promise.reject(new CryptoError('missing chunk'))
}

describe('contents', () => {
  it.each(vectors.contents)('$name', async (entry) => {
    const { plaintext, layout, key, chunks, content } = await rebuild(entry)
    expect(layout.chunkCount).toBe(entry.chunk_count)
    expect(toBase64Url(await sha256(plaintext))).toBe(entry.plaintext_sha256)
    expect(chunks).toHaveLength(entry.records.length)
    for (const { index, size, sha256: hash, record } of entry.records) {
      const chunk = chunks[index]
      expect(chunk?.record.length).toBe(size)
      expect(toBase64Url(chunk?.hash ?? new Uint8Array())).toBe(hash)
      if (record !== undefined) expect(chunk?.record).toEqual(b64(record))
    }
    const manifest = await withNonce(entry.manifest_nonce, () =>
      sealManifest(key, layout, chunks.map((chunk) => chunk.hash)),
    )
    expect(toBase64Url(manifest.root)).toBe(entry.root)
    expect(toBase64Url(manifest.envelope)).toBe(entry.manifest)
    const sink = new MemorySink()
    await decryptContent(key, content, serve(chunks.map((chunk) => chunk.record)), sink)
    expect(sink.completed).toBe(true)
    expect(toBase64Url(await sha256(concat(...sink.parts)))).toBe(entry.plaintext_sha256)
  })

  it.each(vectors.contents_invalid)('rejects: $name', async (entry) => {
    const source = vectors.contents.find(({ name }) => name === entry.content)
    if (!source) throw new Error('Unknown content')
    const { key, encrypt, chunks, content } = await rebuild(source)
    const records = entry.order.map((index) => chunks[index]?.record.slice() ?? new Uint8Array())
    const { change } = entry
    if (change) {
      const record = records[change.position]
      if (!record) throw new Error('Invalid change')
      if (change.op === 'flip') record[change.offset] = (record[change.offset] ?? 0) ^ 1
      if (change.op === 'truncate') records[change.position] = record.slice(0, change.size)
      if (change.op === 'reencrypt') {
        const index = entry.order[change.position] ?? -1
        records[change.position] = (await encrypt(index, change.nonce)).record
      }
    }
    const sink = new MemorySink()
    await expectRejection(() => decryptContent(key, content, serve(records), sink), entry.error)
    expect(sink.completed).toBe(false)
    expect(sink.aborted).toBe(true)
  })
})

describe('invalid manifests', () => {
  it.each(vectors.manifests_invalid)('$name', async (entry) => {
    const content = {
      contentId: entry.content_id,
      manifestEnvelope: b64(entry.envelope),
      chunkSize: entry.api_chunk_size,
      chunkCount: entry.api_chunk_count,
    }
    const key = assertKeyLength(b64(entry.content_key))
    await expectRejection(() => openManifest(key, content), entry.error)
  })
})
