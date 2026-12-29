import { Aes256Gcm, CipherSuite, DhkemP256HkdfSha256, HkdfSha256 } from '@hpke/core'
import { concat, utf8, type Bytes } from './bytes'
import type { Context } from './contexts'
import { checkEnvelopeHeader } from './envelope'
import { DecryptionError, FormatError } from './errors'
import { importPublicKey, type AccountKeyPair, type DeviceKeyPair } from './keyPairs'
import { assertKeyLength } from './keys'

const ALG_HPKE_AUTH = 0x02
const ENC_LENGTH = 65
const ENVELOPE_LENGTH = 2 + ENC_LENGTH + 32 + 16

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
  const { enc, ct } = await newSuite().seal(
    {
      senderKey: sender.keys,
      recipientPublicKey: await importPublicKey(recipientPublicKey),
      info: bound,
    },
    key,
    bound,
  )
  return concat(Uint8Array.of(0x01, ALG_HPKE_AUTH), new Uint8Array(enc), new Uint8Array(ct))
}

export async function openHpke(
  recipient: DeviceKeyPair | AccountKeyPair,
  senderPublicKey: Bytes,
  context: Context,
  envelope: Bytes,
): Promise<Bytes> {
  checkEnvelopeHeader(envelope, ALG_HPKE_AUTH)
  if (envelope.length !== ENVELOPE_LENGTH) throw new FormatError('Invalid HPKE envelope length')
  const sender = await importPublicKey(senderPublicKey)
  const bound = utf8(context)
  try {
    const plaintext = await newSuite().open(
      {
        recipientKey: recipient.keys,
        senderPublicKey: sender,
        enc: envelope.slice(2, 2 + ENC_LENGTH),
        info: bound,
      },
      envelope.slice(2 + ENC_LENGTH),
      bound,
    )
    return new Uint8Array(plaintext)
  } catch {
    throw new DecryptionError('Decryption failed')
  }
}
