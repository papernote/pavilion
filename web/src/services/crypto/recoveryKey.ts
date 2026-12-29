import { fromBase32, groupByFour, randomBytes, toBase32, type Bytes } from './bytes'
import { FormatError } from './errors'
import { deriveRecoveryAuth, deriveRecoveryWrapKey } from './keys'

export interface RecoveryKeys {
  auth: Bytes
  wrapKey: CryptoKey
}

export function generateRecoveryKey(): Bytes {
  return randomBytes(20)
}

export function formatRecoveryKey(key: Bytes): string {
  if (key.length !== 20) throw new FormatError('Recovery key must be 20 bytes')
  return groupByFour(toBase32(key))
}

export function parseRecoveryKey(text: string): Bytes {
  // Checked before uppercasing because some non-ASCII letters uppercase to ASCII ones.
  const compact = text.replace(/[ \t\n\v\f\r-]/g, '')
  if (!/^[A-Za-z2-7]{32}$/.test(compact)) throw new FormatError('Invalid recovery key')
  return fromBase32(compact.toUpperCase())
}

export async function deriveRecoveryKeys(key: Bytes): Promise<RecoveryKeys> {
  if (key.length !== 20) throw new FormatError('Recovery key must be 20 bytes')
  const [auth, wrapKey] = await Promise.all([deriveRecoveryAuth(key), deriveRecoveryWrapKey(key)])
  return { auth, wrapKey }
}
