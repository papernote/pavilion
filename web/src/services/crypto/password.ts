import { argon2InWorker } from './argon2'
import { fromBase64Url, groupByFour, randomBytes, toBase32, toBase64Url, utf8, type Bytes } from './bytes'
import { KdfParametersError, PasswordError } from './errors'
import { deriveAuthKey, derivePasswordWrapKey } from './keys'

export interface Kdf {
  alg: 'argon2id'
  m: number
  t: number
  p: number
  salt: string
}

interface PasswordKeys {
  authKey: Bytes
  wrapKey: CryptoKey
}

const MIN_PASSWORD_LENGTH = 12

const LIMITS = { m: [65536, 262144], t: [3, 10], p: [1, 4] } as const

export function newKdf(m = 65536): Kdf {
  return { alg: 'argon2id', m, t: 3, p: 1, salt: toBase64Url(randomBytes(16)) }
}

function checkedSalt(kdf: Kdf): Bytes {
  if ((kdf.alg as string) !== 'argon2id') throw new KdfParametersError('Unknown KDF')
  for (const name of ['m', 't', 'p'] as const) {
    const [min, max] = LIMITS[name]
    const value = kdf[name]
    if (!Number.isInteger(value) || value < min || value > max) {
      throw new KdfParametersError(`KDF parameter ${name} is out of range`)
    }
  }
  const salt = fromBase64Url(kdf.salt)
  if (salt.length !== 16) throw new KdfParametersError('KDF salt must be 16 bytes')
  return salt
}

function normalize(password: string): string {
  if (/\p{Surrogate}/u.test(password)) throw new PasswordError('invalid-unicode')
  return password.normalize('NFKC')
}

export function checkNewPassword(password: string, minLength = MIN_PASSWORD_LENGTH): void {
  const normalized = normalize(password)
  // Normalization can lengthen or shorten a password, so both forms must be long enough.
  if (Math.min(Array.from(password).length, Array.from(normalized).length) < minLength) {
    throw new PasswordError('too-short', minLength)
  }
}

/** Shorter than for accounts, because only someone who also has the secret of the link can guess. */
export const checkLinkPassword = (password: string) => checkNewPassword(password, 8)

/** 80 random bits in small letters and digits, so that the password is easy to read out and to type on a phone. */
export const generateLinkPassword = () => groupByFour(toBase32(randomBytes(10))).toLowerCase()

export async function deriveMaster(password: string, kdf: Kdf): Promise<Bytes> {
  const salt = checkedSalt(kdf)
  const { m, t, p } = kdf
  return argon2InWorker({ password: utf8(normalize(password)), salt, m, t, p })
}

export async function derivePasswordKeys(password: string, kdf: Kdf): Promise<PasswordKeys> {
  const master = await deriveMaster(password, kdf)
  const [authKey, wrapKey] = await Promise.all([
    deriveAuthKey(master),
    derivePasswordWrapKey(master),
  ])
  master.fill(0)
  return { authKey, wrapKey }
}

export async function createPasswordKeys(password: string): Promise<PasswordKeys & { kdf: Kdf }> {
  checkNewPassword(password)
  const kdf = newKdf()
  return { kdf, ...(await derivePasswordKeys(password, kdf)) }
}
