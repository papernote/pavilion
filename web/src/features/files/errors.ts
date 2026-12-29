import { t } from '@/i18n'
import { ApiError } from '@/services/api/client'
import { CryptoError } from '@/services/crypto'
import { quotaMessage } from '@/utils/quotaMessage'

/** An error whose message is written for the user. */
export class UserError extends Error {
  override name = 'UserError'
}

export function describeError(error: unknown): string {
  if (error instanceof UserError) return error.message
  if (error instanceof ApiError) {
    switch (error.code) {
      case 'network':
        return navigator.onLine ? t('errors.network') : t('errors.offline')
      case 'quota_exceeded':
        return quotaMessage(error.message)
      case 'too_large':
        return t('errors.fileTooLarge')
      case 'not_found':
        return t('errors.itemNotFound')
      case 'gone':
        return t('errors.contentGone')
      case 'conflict':
        return t('errors.itemConflict')
      case 'rate_limited':
        return t('errors.tooManyRequests')
      default:
        return t('errors.requestFailed')
    }
  }
  if (error instanceof CryptoError) return t('errors.dataCheckFailed')
  return t('errors.generic')
}
