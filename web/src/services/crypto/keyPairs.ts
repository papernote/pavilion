import { concat, equalBytes, type Bytes } from './bytes'
import { FormatError } from './errors'

const P256 = { name: 'ECDH', namedCurve: 'P-256' } as const
const PUBLIC_KEY_LENGTH = 65

interface KeyPair<Role extends 'device' | 'account'> {
  role: Role
  keys: CryptoKeyPair
  publicKey: Bytes
}

export type DeviceKeyPair = KeyPair<'device'>
export type AccountKeyPair = KeyPair<'account'>

export async function importPublicKey(raw: Bytes): Promise<CryptoKey> {
  if (raw.length !== PUBLIC_KEY_LENGTH || raw[0] !== 0x04) {
    throw new FormatError('Public key must be an uncompressed P-256 point')
  }
  try {
    return await crypto.subtle.importKey('raw', raw, P256, true, [])
  } catch {
    throw new FormatError('Public key is not on P-256')
  }
}

async function exportPublicKey(key: CryptoKey): Promise<Bytes> {
  return new Uint8Array(await crypto.subtle.exportKey('raw', key))
}

export async function generateDeviceKeyPair(): Promise<DeviceKeyPair> {
  const keys = await crypto.subtle.generateKey(P256, false, ['deriveBits'])
  return { role: 'device', keys, publicKey: await exportPublicKey(keys.publicKey) }
}

export async function generateAccountPkcs8(): Promise<Bytes> {
  const keys = await crypto.subtle.generateKey(P256, true, ['deriveBits'])
  return new Uint8Array(await crypto.subtle.exportKey('pkcs8', keys.privateKey))
}

class DerReader {
  private offset = 0
  private readonly data: Bytes

  constructor(data: Bytes) {
    this.data = data
  }

  peek(): number | undefined {
    return this.data[this.offset]
  }

  read(tag: number): Bytes {
    if (this.byte() !== tag) throw new FormatError('Unexpected DER tag')
    let length = this.byte()
    if (length === 0x81) {
      length = this.byte()
      if (length < 0x80) throw new FormatError('Non-minimal DER length')
    } else if (length >= 0x80) {
      throw new FormatError('Unsupported DER length')
    }
    const end = this.offset + length
    if (end > this.data.length) throw new FormatError('Truncated DER')
    const value = this.data.subarray(this.offset, end)
    this.offset = end
    return value
  }

  finish(): void {
    if (this.offset !== this.data.length) throw new FormatError('Trailing DER data')
  }

  private byte(): number {
    const value = this.data[this.offset++]
    if (value === undefined) throw new FormatError('Truncated DER')
    return value
  }
}

const P256_OID = [0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07]
const EC_P256_ALGORITHM = Uint8Array.of(
  ...[0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01],
  ...P256_OID,
)

function expect(actual: Bytes, expected: Uint8Array): void {
  if (!equalBytes(actual, expected)) throw new FormatError('Unexpected DER value')
}

function publicKeyFromPkcs8(pkcs8: Bytes): Bytes {
  const outer = new DerReader(pkcs8)
  const info = new DerReader(outer.read(0x30))
  outer.finish()
  expect(info.read(0x02), Uint8Array.of(0))
  expect(info.read(0x30), EC_P256_ALGORITHM)
  const wrapper = new DerReader(info.read(0x04))
  info.finish()
  const ecKey = new DerReader(wrapper.read(0x30))
  wrapper.finish()
  expect(ecKey.read(0x02), Uint8Array.of(1))
  if (ecKey.read(0x04).length !== 32) throw new FormatError('Invalid P-256 private key length')
  if (ecKey.peek() === 0xa0) expect(ecKey.read(0xa0), Uint8Array.from(P256_OID))
  if (ecKey.peek() === undefined) throw new FormatError('Private key lacks its public key')
  const publicField = new DerReader(ecKey.read(0xa1))
  ecKey.finish()
  const bits = publicField.read(0x03)
  publicField.finish()
  if (bits[0] !== 0) throw new FormatError('Invalid public key encoding')
  return bits.slice(1)
}

async function belongTogether(privateKey: CryptoKey, publicKey: CryptoKey): Promise<boolean> {
  const probe = await crypto.subtle.generateKey(P256, false, ['deriveBits'])
  const [a, b] = await Promise.all([
    crypto.subtle.deriveBits({ name: 'ECDH', public: probe.publicKey }, privateKey, 256),
    crypto.subtle.deriveBits({ name: 'ECDH', public: publicKey }, probe.privateKey, 256),
  ])
  return equalBytes(new Uint8Array(a), new Uint8Array(b))
}

export async function importAccountKeyPair(pkcs8: Bytes): Promise<AccountKeyPair> {
  const raw = publicKeyFromPkcs8(pkcs8)
  const publicKey = await importPublicKey(raw)
  let privateKey: CryptoKey
  try {
    privateKey = await crypto.subtle.importKey('pkcs8', pkcs8, P256, false, ['deriveBits'])
  } catch {
    throw new FormatError('Invalid private key')
  }
  // The embedded public key is only a claim, and engines differ in whether they verify it.
  if (!(await belongTogether(privateKey, publicKey))) {
    throw new FormatError('Private key does not match its public key')
  }
  return { role: 'account', keys: { privateKey, publicKey }, publicKey: concat(raw) }
}
