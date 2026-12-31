import { Aes256Gcm, CipherSuite, DhkemP256HkdfSha256, HkdfSha256 } from '@hpke/core'
import { ml_kem1024 } from '@noble/post-quantum/ml-kem.js'
import { concat, utf8, type Bytes } from './bytes'
import type { Context } from './contexts'
import { checkEnvelopeHeader } from './envelope'
import { DecryptionError, FormatError } from './errors'
import { importPublicKey, type AccountKeyPair, type DeviceKeyPair } from './keyPairs'
import { assertKeyLength } from './keys'

const ALG_HPKE_ML_KEM = 0x03
const ENC_START = 2 + 1568
const CIPHERTEXT_START = ENC_START + 65
const ENVELOPE_LENGTH = CIPHERTEXT_START + 32 + 16

/** The ML-KEM secret is the HPKE pre-shared key, so opening requires breaking both P-256 and ML-KEM. */
const preSharedKey = (key: Bytes) => ({ key, id: utf8('pavilion/v1/ml-kem-1024') })

const newSuite = () =>
  new CipherSuite({
    kem: new DhkemP256HkdfSha256(),
    kdf: new HkdfSha256(),
    aead: new Aes256Gcm(),
  })

export async function sealHpke(
  sender: AccountKeyPair,
  recipientPublicKey: Bytes,
  context: Context,
  key: Bytes,
): Promise<Bytes> {
  assertKeyLength(key)
  const bound = utf8(context)
  const recipient = await importPublicKey(recipientPublicKey)
  const { cipherText, sharedSecret } = recipient.kem.encapsulate()
  const { enc, ct } = await newSuite().seal(
    {
      senderKey: sender.keys,
      recipientPublicKey: recipient.point,
      psk: preSharedKey(sharedSecret),
      info: bound,
    },
    key,
    bound,
  )
  return concat(Uint8Array.of(0x01, ALG_HPKE_ML_KEM), cipherText, new Uint8Array(enc), new Uint8Array(ct))
}

export async function openHpke(
  recipient: DeviceKeyPair | AccountKeyPair,
  senderPublicKey: Bytes,
  context: Context,
  envelope: Bytes,
): Promise<Bytes> {
  checkEnvelopeHeader(envelope, ALG_HPKE_ML_KEM)
  if (envelope.length !== ENVELOPE_LENGTH) throw new FormatError('Invalid HPKE envelope length')
  const sender = await importPublicKey(senderPublicKey)
  const bound = utf8(context)
  try {
    const { secretKey } = ml_kem1024.keygen(recipient.kemSeed)
    const plaintext = await newSuite().open(
      {
        recipientKey: recipient.keys,
        senderPublicKey: sender.point,
        psk: preSharedKey(ml_kem1024.decapsulate(envelope.subarray(2, ENC_START), secretKey)),
        enc: envelope.slice(ENC_START, CIPHERTEXT_START),
        info: bound,
      },
      envelope.slice(CIPHERTEXT_START),
      bound,
    )
    return new Uint8Array(plaintext)
  } catch {
    throw new DecryptionError('Decryption failed')
  }
}
