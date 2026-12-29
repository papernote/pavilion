import { t } from '@/i18n'
import type { Share } from '@/services/api/types'
import { cleanText } from '@/utils/foreignText'
import { formatDate, formatDateTime } from '@/utils/formatDate'
import { hasExpired } from './expiry'

export const shareTarget = ({ type, recipient }: Share) =>
  type === 'link' ? t('sharing.publicLink') : (recipient ? cleanText(recipient.username) : t('sharing.deletedUser'))

export function describeExpiry(expiresAt: number | null): string {
  if (expiresAt === null) return t('sharing.expiresNever')
  return hasExpired(expiresAt)
    ? t('sharing.expired', { date: formatDate(expiresAt) })
    : t('sharing.expires', { date: formatDateTime(expiresAt) })
}

export function describeShare({ created_at, expires_at, item_count: count }: Share): string {
  const values = { date: formatDate(created_at), expiry: describeExpiry(expires_at) }
  return count > 1 ? t('sharing.sharedOnWithCount', { count, ...values }) : t('sharing.sharedOn', values)
}
