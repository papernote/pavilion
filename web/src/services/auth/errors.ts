import { type PlainMessageKey, t } from '@/i18n'
import { ApiError, type ApiErrorCode } from '@/services/api/client'
import {
  AccountNameMismatchError,
  DecryptionError,
  FormatError,
  PasswordError,
  PinnedKeyMismatchError,
  UnsupportedVersionError,
  VaultRollbackError,
} from '@/services/crypto'
import { VaultLockedError } from '@/services/vault/session'
import { quotaMessage } from '@/utils/quotaMessage'
import { KeyStorageError } from './keyStore'

/** Its message is written for the user and shown as it is. */
export class AccountError extends Error {
  override name = 'AccountError'
}

export class WrongPasswordError extends AccountError {
  override name = 'WrongPasswordError'

  constructor() {
    super(t('errors.wrongPassword'))
  }
}

export class InvalidRecoveryKeyError extends AccountError {
  override name = 'InvalidRecoveryKeyError'

  constructor() {
    super(t('errors.invalidRecoveryKey'))
  }
}

export class VaultChangedError extends AccountError {
  override name = 'VaultChangedError'

  constructor() {
    super(t('errors.vaultChanged'))
  }
}

/** Proof that a change with an unknown outcome is not in effect and cannot come into effect later. */
export class ChangeNotAppliedError extends VaultChangedError {
  override name = 'ChangeNotAppliedError'
}

export class WrongAccountError extends AccountError {
  override name = 'WrongAccountError'

  constructor() {
    super(t('errors.wrongAccount'))
  }
}

/** The change failed before any request that could apply it. */
export class NotSentError extends AccountError {
  override name = 'NotSentError'

  constructor(cause: unknown) {
    super(t('errors.notSent'), { cause })
  }
}

const isRejection = (error: unknown) =>
  error instanceof ApiError &&
  error.status >= 400 &&
  error.status < 500 &&
  error.status !== 408 &&
  error.code !== 'invalid_response'

/** Everything else, such as an unusable success answer, leaves open whether a first request was applied. */
export const isNotApplied = (error: unknown) =>
  isRejection(error) ||
  error instanceof VaultChangedError ||
  error instanceof WrongPasswordError ||
  error instanceof NotSentError

export class NoDeviceKeyError extends AccountError {
  override name = 'NoDeviceKeyError'

  constructor() {
    super(t('errors.noDeviceKey'))
  }
}

const CODE_MESSAGES: Record<Exclude<ApiErrorCode, 'rate_limited' | 'quota_exceeded'>, PlainMessageKey> = {
  unauthorized: 'errors.unauthorized',
  device_required: 'errors.deviceRequired',
  totp_required: 'errors.totpRequired',
  totp_invalid: 'errors.totpInvalid',
  csrf: 'errors.csrf',
  not_found: 'errors.notFound',
  conflict: 'errors.conflict',
  bad_request: 'errors.badRequest',
  forbidden: 'errors.forbidden',
  external_api_disabled: 'errors.externalApiDisabled',
  insufficient_scope: 'errors.forbidden',
  gone: 'errors.notFound',
  too_large: 'errors.tooLarge',
  network: 'errors.network',
  invalid_response: 'errors.invalidResponse',
  server_full: 'errors.serverFull',
  internal: 'errors.internal',
}

const waitTime = (seconds: number) =>
  seconds < 60 ? t('common.seconds', { count: seconds }) : t('common.minutes', { count: Math.ceil(seconds / 60) })

export function describeError(error: unknown, overrides: Partial<Record<ApiErrorCode, string>> = {}): string {
  if (error instanceof ApiError) {
    const override = overrides[error.code]
    if (override) return override
    if (error.code === 'quota_exceeded') return quotaMessage(error.message)
    if (error.code === 'rate_limited') {
      return error.retryAfter === null
        ? t('errors.tooManyAttempts')
        : t('errors.tooManyAttemptsFor', { time: waitTime(error.retryAfter) })
    }
    return t(CODE_MESSAGES[error.code])
  }
  if (error instanceof AccountError || error instanceof KeyStorageError) return error.message
  if (error instanceof PasswordError) {
    return error.problem === 'too-short' ? t('errors.passwordTooShort', { count: error.minLength }) : t('errors.passwordCharacters')
  }
  if (error instanceof PinnedKeyMismatchError) return t('errors.pinnedKeyMismatch')
  if (error instanceof VaultRollbackError) return t('errors.vaultRolledBack')
  if (error instanceof AccountNameMismatchError) return new WrongAccountError().message
  if (error instanceof UnsupportedVersionError) return t('errors.newerVersion')
  if (error instanceof DecryptionError || error instanceof FormatError) return t('errors.keysNotOpened')
  if (error instanceof VaultLockedError) return t('errors.vaultLocked')
  return t('errors.generic')
}
