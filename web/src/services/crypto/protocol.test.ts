import { describe, expect, it } from 'vitest'
import {
  concat,
  fromBase32,
  fromBase64Url,
  randomBytes,
  toBase32,
  toBase64Url,
  utf8,
} from './bytes'
import * as api from './index'
import { generateAccountPkcs8, importAccountKeyPair, importPublicKey } from './keyPairs'
import { decodeMetadata, encodeMetadata } from './metadata'
import { deriveMaster, newKdf } from './password'

const ids = () => ({ userId: api.newId(), deviceId: api.newId(), vaultVersion: 1 })

function flipped(bytes: api.Bytes, index: number): api.Bytes {
  const copy = bytes.slice()
  copy[index] = (copy[index] ?? 0) ^ 1
  return copy
}

function withByte(bytes: api.Bytes, index: number, value: number): api.Bytes {
  const copy = bytes.slice()
  copy[index] = value
  return copy
}

describe('encodings', () => {
  it.each([0, 1, 2, 3, 20, 10000])('round trips %i bytes', (length) => {
    const bytes = new Uint8Array(length).map((_, i) => i * 7)
    expect(fromBase64Url(toBase64Url(bytes))).toEqual(bytes)
    expect(fromBase32(toBase32(bytes))).toEqual(bytes)
  })

  it('matches RFC 4648', () => {
    expect(toBase32(utf8('foobar'))).toBe('MZXW6YTBOI')
  })

  it.each(['AA==', 'A', 'AB', 'A+', 'AA\n'])('rejects base64url %j', (text) => {
    expect(() => fromBase64Url(text)).toThrow(api.FormatError)
  })
})

describe('passwords', () => {
  it('requires 12 characters before and after normalization', () => {
    expect(() => api.checkNewPassword('elevenchars')).toThrow(api.PasswordError)
    expect(() => api.checkNewPassword('\u{1F511}'.repeat(6))).toThrow(api.PasswordError)
    expect(() => api.checkNewPassword('\uFDFA')).toThrow(api.PasswordError)
    expect(() => api.checkNewPassword('e\u0301'.repeat(6))).toThrow(api.PasswordError)
    expect(() => api.checkNewPassword(' twelve char')).not.toThrow()
  })

  it('rejects unpaired surrogates', async () => {
    await expect(deriveMaster('long password \ud800', newKdf())).rejects.toMatchObject({
      problem: 'invalid-unicode',
    })
  })

  it.each([
    { m: 65535 },
    { m: 262145 },
    { t: 2 },
    { t: 11 },
    { p: 0 },
    { p: 5 },
    { t: 3.5 },
    { alg: 'argon2i' as 'argon2id' },
    { salt: toBase64Url(new Uint8Array(15)) },
  ])('rejects KDF parameters %j', async (change) => {
    await expect(deriveMaster('password', { ...newKdf(), ...change })).rejects.toThrow(
      api.KdfParametersError,
    )
  })

  it('unlocks the vault with the password', async () => {
    const vault = api.generateVaultKey()
    const scope = ids()
    const created = await api.createPasswordKeys('correct horse battery')
    const envelope = await api.sealVaultKeyWithPassword(created.wrapKey, vault, scope)
    const again = await api.derivePasswordKeys('correct horse battery', created.kdf)
    expect(again.authKey).toEqual(created.authKey)
    expect(again.wrapKey.extractable).toBe(false)
    expect(await api.openVaultKeyWithPassword(again.wrapKey, envelope, scope)).toEqual(vault)
    await expect(
      api.openVaultKeyWithRecovery(again.wrapKey, envelope, scope),
    ).rejects.toThrow(api.DecryptionError)
  })

  it('are tested without the envelope, but only with the vault key', async () => {
    const vault = api.generateVaultKey()
    const scope = ids()
    const [own, other] = await Promise.all([api.createPasswordKeys('correct horse battery'), api.createPasswordKeys('another long password')])
    const envelope = await api.sealVaultKeyWithPassword(own.wrapKey, vault, scope)
    const check = concat(envelope.subarray(0, 14), await api.sha256(envelope))
    expect(await api.isVaultPassword(own.wrapKey, vault, check, scope)).toBe(true)
    expect(await api.isVaultPassword(other.wrapKey, vault, check, scope)).toBe(false)
    expect(await api.isVaultPassword(own.wrapKey, api.generateVaultKey(), check, scope)).toBe(false)
    expect(await api.isVaultPassword(own.wrapKey, vault, check, { ...scope, vaultVersion: 2 })).toBe(false)
    // An unusable check must not look like a password that differs.
    for (const broken of [check.subarray(0, 45), new Uint8Array(0), withByte(check, 0, 2)]) {
      await expect(api.isVaultPassword(own.wrapKey, vault, broken, scope)).rejects.toThrow(api.CryptoError)
    }
  })
})

describe('recovery key', () => {
  it('formats, parses and opens the vault', async () => {
    const key = api.generateRecoveryKey()
    const shown = api.formatRecoveryKey(key)
    expect(shown).toMatch(/^([A-Z2-7]{4}-){7}[A-Z2-7]{4}$/)
    expect(api.parseRecoveryKey(` ${shown.toLowerCase().replaceAll('-', ' ')}`)).toEqual(key)
    expect(api.parseRecoveryKey(`\r\n${shown.replaceAll('-', '\t\n\v\f\r -')}\n`)).toEqual(key)
    const vault = api.generateVaultKey()
    const scope = ids()
    const { wrapKey } = await api.deriveRecoveryKeys(key)
    const envelope = await api.sealVaultKeyWithRecovery(wrapKey, vault, scope)
    expect(await api.openVaultKeyWithRecovery(wrapKey, envelope, scope)).toEqual(vault)
  })

  it.each(['', 'AAAA', 'A'.repeat(33), '1'.repeat(32), `\u0131${'A'.repeat(31)}`, `\u00a0${'A'.repeat(32)}`])(
    'rejects %j',
    (text) => expect(() => api.parseRecoveryKey(text)).toThrow(api.FormatError),
  )
})

describe('contexts', () => {
  it.each(['', 'A'.repeat(32), 'a'.repeat(31), `${'a'.repeat(32)}\n`, `${'a'.repeat(31)}|`])(
    'rejects ID %j',
    (id) => expect(() => api.contexts.accountKey(id)).toThrow(api.FormatError),
  )

  it.each([0, -1, 1.5, NaN, 2 ** 53])('rejects vault version %d', (version) => {
    expect(() => api.contexts.vaultKeyPassword(api.newId(), version)).toThrow(api.FormatError)
  })
})

describe('symmetric envelopes', () => {
  it('rejects changed, truncated and unsupported envelopes', async () => {
    const vault = api.generateVaultKey()
    const [userId, nodeId] = [api.newId(), api.newId()]
    const nodeKey = api.generateNodeKey()
    const envelope = await api.sealNodeKey(vault, nodeKey, userId, nodeId)
    const open = (bytes: api.Bytes, key = vault, node = nodeId) =>
      api.openNodeKey(key, bytes, userId, node)
    expect(await open(envelope)).toEqual(nodeKey)
    expect(await api.sealNodeKey(vault, nodeKey, userId, nodeId)).not.toEqual(envelope)
    await expect(open(envelope, api.generateVaultKey())).rejects.toThrow(api.DecryptionError)
    await expect(open(envelope, vault, api.newId())).rejects.toThrow(api.DecryptionError)
    await expect(open(flipped(envelope, envelope.length - 1))).rejects.toThrow(api.DecryptionError)
    await expect(open(flipped(envelope, 2))).rejects.toThrow(api.DecryptionError)
    await expect(open(envelope.slice(0, -1))).rejects.toThrow(api.DecryptionError)
    await expect(open(envelope.slice(0, 20))).rejects.toThrow(api.FormatError)
    await expect(open(withByte(envelope, 0, 2))).rejects.toThrow(api.UnsupportedVersionError)
    await expect(open(withByte(envelope, 1, 2))).rejects.toThrow(api.UnsupportedAlgorithmError)
  })

  it('opens link shares from the URL fragment', async () => {
    const secret = api.generateLinkSecret()
    const shareKey = api.generateShareKey()
    const shareId = api.newId()
    const envelope = await api.sealShareKeyForLink(secret, shareKey, shareId)
    const link = new URL(api.formatShareLink('https://host', shareId, secret))
    expect(link.pathname).toBe(`/s/${shareId}`)
    const parsed = api.parseLinkFragment(link.hash)
    expect(await api.openShareKeyFromLink(parsed, envelope, shareId)).toEqual(shareKey)
    expect(() => api.parseLinkFragment('#AAAA')).toThrow(api.FormatError)
  })

  it('keeps a share key for its owner, bound to the account and the share', async () => {
    const [vault, next, shareKey] = [api.generateVaultKey(), api.generateVaultKey(), api.generateShareKey()]
    const [userId, shareId] = [api.newId(), api.newId()]
    const envelope = await api.sealShareKeyForOwner(vault, shareKey, userId, shareId)
    const resealed = await api.resealShareKeyForOwner(vault, next, envelope, userId, shareId)
    expect(await api.openShareKeyForOwner(next, resealed, userId, shareId)).toEqual(shareKey)
    await expect(api.openShareKeyForOwner(vault, resealed, userId, shareId)).rejects.toThrow(api.DecryptionError)
    await expect(api.openShareKeyForOwner(vault, envelope, api.newId(), shareId)).rejects.toThrow(api.DecryptionError)
    await expect(api.openShareKeyForOwner(vault, envelope, userId, api.newId())).rejects.toThrow(api.DecryptionError)
    await expect(api.openNodeKey(vault, envelope, userId, shareId)).rejects.toThrow(api.DecryptionError)
  })

  it('opens a link with a password only with both secrets', async () => {
    const [secret, shareKey, shareId] = [api.generateLinkSecret(), api.generateShareKey(), api.newId()]
    await expect(api.createLinkPasswordKeys(secret, '7 chars')).rejects.toThrow(api.PasswordError)
    const { kdf, proof, wrapKey } = await api.createLinkPasswordKeys(secret, 'eight ch')
    const envelope = await api.sealShareKeyForLinkPassword(wrapKey, shareKey, shareId)
    const same = await api.deriveLinkPasswordKeys(secret, 'eight ch', kdf)
    expect(same.proof).toEqual(proof)
    expect(await api.openShareKeyFromLinkPassword(same.wrapKey, envelope, shareId)).toEqual(shareKey)
    await expect(api.openShareKeyFromLinkPassword(same.wrapKey, envelope, api.newId())).rejects.toThrow(api.DecryptionError)
    for (const other of [
      await api.deriveLinkPasswordKeys(secret, 'eight hc', kdf),
      await api.deriveLinkPasswordKeys(api.generateLinkSecret(), 'eight ch', kdf),
    ]) {
      expect(other.proof).not.toEqual(proof)
      await expect(api.openShareKeyFromLinkPassword(other.wrapKey, envelope, shareId)).rejects.toThrow(api.DecryptionError)
    }
    await expect(api.openShareKeyFromLink(secret, envelope, shareId)).rejects.toThrow(api.DecryptionError)
  })
})

describe('key pairs', () => {
  it('creates device keys that cannot be exported', async () => {
    const device = await api.generateDeviceKeyPair()
    expect(device.publicKey).toHaveLength(65)
    expect(device.keys.privateKey.extractable).toBe(false)
    await expect(crypto.subtle.exportKey('pkcs8', device.keys.privateKey)).rejects.toThrow()
  })

  it('seals, opens and rotates the account key', async () => {
    const [vault, next, userId] = [api.generateVaultKey(), api.generateVaultKey(), api.newId()]
    const { account, envelope } = await api.createAccountKey(vault, userId)
    const opened = await api.openAccountKey(vault, envelope, userId, account.publicKey)
    expect(opened.publicKey).toEqual(account.publicKey)
    expect(opened.keys.privateKey.extractable).toBe(false)
    const resealed = await api.resealAccountKey(vault, next, envelope, userId, account.publicKey)
    expect((await api.openAccountKey(next, resealed, userId, null)).publicKey).toEqual(
      account.publicKey,
    )
    const other = await api.generateDeviceKeyPair()
    await expect(api.openAccountKey(vault, envelope, userId, other.publicKey)).rejects.toThrow(
      api.PinnedKeyMismatchError,
    )
    await expect(api.resealAccountKey(vault, next, envelope, userId, other.publicKey)).rejects.toThrow(
      api.PinnedKeyMismatchError,
    )
  })

  it('rejects PKCS#8 with a foreign or malformed public key', async () => {
    const pkcs8 = await generateAccountPkcs8()
    expect(pkcs8).toHaveLength(138)
    expect((await importAccountKeyPair(pkcs8)).publicKey).toEqual(pkcs8.slice(-65))
    const foreign = concat(pkcs8.slice(0, -65), (await generateAccountPkcs8()).slice(-65))
    for (const bad of [foreign, concat(pkcs8, randomBytes(1)), pkcs8.slice(0, -1)]) {
      await expect(importAccountKeyPair(bad)).rejects.toThrow(api.FormatError)
    }
  })

  it('rejects PKCS#8 without a public key', async () => {
    const scalar = (await generateAccountPkcs8()).slice(36, 68)
    const ecKey = concat(Uint8Array.of(0x30, 0x25, 0x02, 0x01, 0x01, 0x04, 0x20), scalar)
    const algorithm = (await generateAccountPkcs8()).slice(6, 27)
    const bare = concat(
      Uint8Array.of(0x30, 0x41, 0x02, 0x01, 0x00),
      algorithm,
      Uint8Array.of(0x04, 0x27),
      ecKey,
    )
    await expect(importAccountKeyPair(bare)).rejects.toThrow('lacks its public key')
  })

  it('rejects invalid public points', async () => {
    const { publicKey } = await api.generateDeviceKeyPair()
    for (const bad of [flipped(publicKey, 64), publicKey.slice(1), withByte(publicKey, 0, 2)]) {
      await expect(importPublicKey(bad)).rejects.toThrow(api.FormatError)
    }
  })
})

describe('HPKE envelopes', () => {
  it('delivers the vault key only to the intended device and context', async () => {
    const scope = ids()
    const vault = api.generateVaultKey()
    const { account } = await api.createAccountKey(vault, scope.userId)
    const [device, other] = [await api.generateDeviceKeyPair(), await api.generateDeviceKeyPair()]
    const envelope = await api.sealVaultKeyForDevice(account, device.publicKey, vault, scope)
    expect(envelope).toHaveLength(115)
    const open = (bytes = envelope, to = device, from = account.publicKey, at = scope) =>
      api.openVaultKeyForDevice(to, from, bytes, at)
    expect(await open()).toEqual(vault)
    await expect(open(envelope, other)).rejects.toThrow(api.DecryptionError)
    await expect(open(envelope, device, other.publicKey)).rejects.toThrow(api.DecryptionError)
    await expect(
      open(envelope, device, account.publicKey, { ...scope, vaultVersion: 2 }),
    ).rejects.toThrow(api.DecryptionError)
    await expect(open(flipped(envelope, 114))).rejects.toThrow(api.DecryptionError)
    await expect(open(flipped(envelope, 66))).rejects.toThrow(api.DecryptionError)
    await expect(open(envelope.slice(0, -1))).rejects.toThrow(api.FormatError)
    await expect(open(withByte(envelope, 0, 2))).rejects.toThrow(api.UnsupportedVersionError)
    await expect(open(withByte(envelope, 1, 1))).rejects.toThrow(api.UnsupportedAlgorithmError)
  })

  it('binds each node key to its share and node', async () => {
    const [shareKey, nodeKey] = [api.generateShareKey(), api.generateNodeKey()]
    const [shareId, nodeId] = [api.newId(), api.newId()]
    const envelope = await api.sealSharedNodeKey(shareKey, nodeKey, shareId, nodeId)
    expect(await api.openSharedNodeKey(shareKey, envelope, shareId, nodeId)).toEqual(nodeKey)
    await expect(api.openSharedNodeKey(shareKey, envelope, api.newId(), nodeId)).rejects.toThrow(api.DecryptionError)
    await expect(api.openSharedNodeKey(shareKey, envelope, shareId, api.newId())).rejects.toThrow(api.DecryptionError)
    await expect(api.openSharedNodeKey(api.generateShareKey(), envelope, shareId, nodeId)).rejects.toThrow(api.DecryptionError)
  })

  it('gives a share key to another user', async () => {
    const [ownerId, recipientId] = [api.newId(), api.newId()]
    const owner = (await api.createAccountKey(api.generateVaultKey(), ownerId)).account
    const recipient = (await api.createAccountKey(api.generateVaultKey(), recipientId)).account
    const scope = { shareId: api.newId(), ownerId, recipientId }
    const shareKey = api.generateShareKey()
    const envelope = await api.sealShareKeyForUser(owner, recipient.publicKey, shareKey, scope)
    expect(await api.openShareKeyFromUser(recipient, owner.publicKey, envelope, scope)).toEqual(shareKey)
    await expect(
      api.openShareKeyFromUser(recipient, recipient.publicKey, envelope, scope),
    ).rejects.toThrow(api.DecryptionError)
  })
})

describe('account fingerprint', () => {
  it('depends on every input', async () => {
    const [a, b] = [await api.generateDeviceKeyPair(), await api.generateDeviceKeyPair()]
    const id = api.newId()
    const code = await api.accountFingerprint(id, a.publicKey)
    expect(code).toMatch(/^([A-Z2-7]{4}-){7}[A-Z2-7]{4}$/)
    expect(await api.accountFingerprint(id, b.publicKey)).not.toBe(code)
    expect(await api.accountFingerprint(api.newId(), a.publicKey)).not.toBe(code)
  })
})

describe('metadata', () => {
  const padded = (json: string) => utf8(json.padEnd(256))

  it('round trips and pads to 256 bytes', () => {
    const metadata = { name: 'résumé.pdf', mime: 'application/pdf', size: 5, modified: 17, description: '' }
    const encoded = encodeMetadata(metadata)
    expect(encoded).toHaveLength(256)
    expect(decodeMetadata(encoded)).toEqual(metadata)
    const base = encodeMetadata({ name: 'a' }).findIndex((byte) => byte === 0x20)
    expect(encodeMetadata({ name: 'a', description: 'x'.repeat(256 - base - 17) })).toHaveLength(256)
    expect(encodeMetadata({ name: 'a', description: 'x'.repeat(256 - base - 16) })).toHaveLength(512)
  })

  it('preserves unknown fields exactly when rewriting', () => {
    const json =
      '{"Name":"x","big":12345678901234567890,"v":1,"name":"a","deep":{"k":["}",{"q":"\\"{"}]},"__proto__":{"p":1}}'
    const rewritten = encodeMetadata({ ...decodeMetadata(padded(json)), name: 'b' })
    const text = new TextDecoder().decode(rewritten).trim()
    expect(text).toBe(
      '{"v":1,"name":"b","Name":"x","big":12345678901234567890,"deep":{"k":["}",{"q":"\\"{"}]},"__proto__":{"p":1}}',
    )
    expect(decodeMetadata(rewritten).name).toBe('b')
  })

  it.each([
    'not json',
    '[]',
    'null',
    '{"name":"a"}',
    '{"v":1}',
    '{"v":1,"Name":"a"}',
    '{"v":1,"name":""}',
    `{"v":1,"name":"${'a'.repeat(256)}"}`,
    '{"v":1,"name":"a","size":-1}',
    '{"v":1,"name":"a","size":"1"}',
    '{"v":1,"name":"a","mime":1}',
    '\ufeff{"v":1,"name":"a"}',
  ])('rejects %s', (json) => {
    expect(() => decodeMetadata(padded(json))).toThrow(api.FormatError)
  })

  it('reads lone surrogate escapes as U+FFFD but never writes them', () => {
    const json = '{"v":1,"name":"a\\ud800\\ud83d\\ude00\\udc00","mime":"\\udfff","description":"\\ud800\\ud800"}'
    expect(decodeMetadata(padded(json))).toEqual({
      name: 'a\ufffd\u{1f600}\ufffd',
      mime: '\ufffd',
      description: '\ufffd\ufffd',
    })
    for (const field of ['name', 'mime', 'description']) {
      expect(() => encodeMetadata({ name: 'a', [field]: 'x\ud800' })).toThrow(api.FormatError)
    }
  })

  it('rejects invalid UTF-8 and newer versions', () => {
    const invalid = padded('{"v":1,"name":"a"}')
    invalid[15] = 0xff
    expect(() => decodeMetadata(invalid)).toThrow(api.FormatError)
    expect(() => decodeMetadata(padded('{"v":2,"title":"a"}'))).toThrow(api.UnsupportedVersionError)
  })

  it('counts names in code points', () => {
    expect(api.isValidName('\u{1F600}'.repeat(255))).toBe(true)
    expect(api.isValidName('\u{1F600}'.repeat(256))).toBe(false)
  })
})

describe('preview allowlist', () => {
  it.each(['text/html', 'image/svg+xml', 'application/xhtml+xml', 'text/xml', 'constructor', '', undefined])(
    'refuses %s',
    (mime) => {
      expect(api.safePreview(mime)).toEqual({ kind: null, blobType: 'application/octet-stream' })
    },
  )

  it('serves text formats as plain text', () => {
    expect(api.safePreview('Text/Markdown; charset=utf-8')).toEqual({
      kind: 'text',
      blobType: 'text/plain',
    })
  })
})
