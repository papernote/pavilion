import { concat, randomBytes, type Bytes } from './bytes'
import {
  DecryptionError,
  FormatError,
  UnsupportedAlgorithmError,
  UnsupportedVersionError,
} from './errors'

const VERSION = 0x01
const ALG_AES_256_GCM = 0x01
export const NONCE_LENGTH = 12
export const TAG_LENGTH = 16

export function checkEnvelopeHeader(envelope: Bytes, algorithm: number): void {
  const [version, alg] = envelope
  if (version === undefined || alg === undefined) throw new FormatError('Truncated envelope')
  if (version !== VERSION) {
    throw new UnsupportedVersionError(`Unsupported envelope version ${version}`)
  }
  if (alg !== algorithm) throw new UnsupportedAlgorithmError(`Unsupported envelope algorithm ${alg}`)
}

export async function sealRecord(key: CryptoKey, aad: Bytes, plaintext: Bytes): Promise<Bytes> {
  const nonce = randomBytes(NONCE_LENGTH)
  const sealed = await crypto.subtle.encrypt(
    { name: 'AES-GCM', iv: nonce, additionalData: aad, tagLength: 128 },
    key,
    plaintext,
  )
  return concat(nonce, new Uint8Array(sealed))
}

export async function openRecord(key: CryptoKey, aad: Bytes, record: Bytes): Promise<Bytes> {
  if (record.length < NONCE_LENGTH + TAG_LENGTH) throw new FormatError('Truncated ciphertext')
  try {
    return new Uint8Array(
      await crypto.subtle.decrypt(
        {
          name: 'AES-GCM',
          iv: record.subarray(0, NONCE_LENGTH),
          additionalData: aad,
          tagLength: 128,
        },
        key,
        record.subarray(NONCE_LENGTH),
      ),
    )
  } catch {
    throw new DecryptionError('Decryption failed')
  }
}

export async function sealEnvelope(key: CryptoKey, aad: Bytes, plaintext: Bytes): Promise<Bytes> {
  return concat(
    Uint8Array.of(VERSION, ALG_AES_256_GCM),
    await sealRecord(key, aad, plaintext),
  )
}

export function openEnvelope(key: CryptoKey, aad: Bytes, envelope: Bytes): Promise<Bytes> {
  checkEnvelopeHeader(envelope, ALG_AES_256_GCM)
  return openRecord(key, aad, envelope.subarray(2))
}
