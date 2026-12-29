import { concat, fromHex, groupByFour, sha256, toBase32, utf8, type Bytes } from './bytes'
import { assertId } from './contexts'
import { importPublicKey } from './keyPairs'

export async function accountFingerprint(userId: string, accountPublicKey: Bytes): Promise<string> {
  await importPublicKey(accountPublicKey)
  const input = concat(utf8('pavilion/v1/account-fingerprint'), fromHex(assertId(userId)), accountPublicKey)
  return groupByFour(toBase32(await sha256(input)).slice(0, 32))
}
