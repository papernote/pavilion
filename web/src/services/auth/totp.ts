import { api } from '@/services/api/client'
import type { EnableTotpRequest } from '@/services/api/types'
import { type Bytes, randomBytes, toBase32, toBase64Url } from '@/services/crypto'
import { confirmPassword, postCredentials } from './credentials'

export const TOTP_CODE_LENGTH = 6

export interface TotpSecret {
  bytes: Bytes
  /** For typing it into an app by hand. */
  text: string
  /** For the QR code. */
  uri: string
}

export function newTotpSecret(username: string): TotpSecret {
  const bytes = randomBytes(20)
  const text = toBase32(bytes)
  const label = encodeURIComponent(`Pavilion:${username}@${window.location.host}`)
  return { bytes, text, uri: `otpauth://totp/${label}?secret=${text}&issuer=Pavilion` }
}

export async function enableTotp(password: string, secret: TotpSecret, code: string): Promise<void> {
  await postCredentials('/account/totp/enable', {
    current_auth_key: await confirmPassword(password),
    secret: toBase64Url(secret.bytes),
    code,
  } satisfies EnableTotpRequest)
}

export async function disableTotp(password: string): Promise<void> {
  await postCredentials('/account/totp/disable', { current_auth_key: await confirmPassword(password) })
}

export const loadTotp = (signal: AbortSignal) => api.get<{ enabled: boolean }>('/account/totp', { signal })
