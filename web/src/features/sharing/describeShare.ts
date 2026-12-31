import { t } from '@/i18n'
import type { Share } from '@/services/api/types'
import { cleanText } from '@/utils/foreignText'
import { formatDate, formatDateTime } from '@/utils/formatDate'
import { hasExpired } from './expiry'
import type { ShareUpdates } from './shareUpdates'

export function shareTarget({ type, recipient, has_password }: Pick<Share, 'type' | 'recipient' | 'has_password'>): string {
  if (type === 'link') return t(has_password ? 'sharing.linkWithPassword' : 'sharing.publicLink')
  return recipient ? cleanText(recipient.username) : t('sharing.deletedUser')
}

/** Undefined for shares that do not take new files. */
export function describeUpdates({ id, updates }: Share, state: ShareUpdates): string | undefined {
  if (!updates) return undefined
  const missing = state.get(id) ?? 0
  return missing > 0 ? t('sharing.updatesLeftOut', { count: missing }) : t('sharing.updatesOn')
}

function expirySentence(expiresAt: number | null, format: (time: number) => string): string {
  if (expiresAt === null) return t('sharing.expiresNever')
  return hasExpired(expiresAt) ? t('sharing.expired', { date: formatDate(expiresAt) }) : t('sharing.expires', { date: format(expiresAt) })
}

export const describeExpiry = (expiresAt: number | null) => expirySentence(expiresAt, formatDateTime)

/** Leaves out the time of day, for places with little room. */
export const describeExpiryDay = (expiresAt: number | null) => expirySentence(expiresAt, formatDate)

export function describeShare({ created_at, expires_at, item_count: count }: Share): string {
  const values = { date: formatDate(created_at), expiry: describeExpiry(expires_at) }
  return count > 1 ? t('sharing.sharedOnWithCount', { count, ...values }) : t('sharing.sharedOn', values)
}
