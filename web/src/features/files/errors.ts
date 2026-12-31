import { t } from '@/i18n'
import { ApiError, type ApiErrorCode } from '@/services/api/client'
import { describeError as describeApiError } from '@/services/auth/errors'
import { CryptoError } from '@/services/crypto'

/** An error whose message is written for the user. */
export class UserError extends Error {
  override name = 'UserError'
}

/** File operations word every code themselves; quota messages come from the shared mapping. */
const fileMessages = (): Record<Exclude<ApiErrorCode, 'quota_exceeded'>, string> => {
  const failed = t('errors.requestFailed')
  return {
    bad_request: failed,
    unauthorized: failed,
    forbidden: failed,
    device_required: failed,
    totp_required: failed,
    totp_invalid: failed,
    csrf: failed,
    external_api_disabled: failed,
    insufficient_scope: failed,
    internal: failed,
    invalid_response: failed,
    network: navigator.onLine ? t('errors.network') : t('errors.offline'),
    too_large: t('errors.fileTooLarge'),
    not_found: t('errors.itemNotFound'),
    gone: t('errors.contentGone'),
    conflict: t('errors.itemConflict'),
    rate_limited: t('errors.tooManyRequests'),
    server_full: t('errors.serverFull'),
  }
}

export function describeError(error: unknown): string {
  if (error instanceof UserError) return error.message
  if (error instanceof ApiError) return describeApiError(error, fileMessages())
  if (error instanceof CryptoError) return t('errors.dataCheckFailed')
  return t('errors.generic')
}
