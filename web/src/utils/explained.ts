import type { ApiErrorCode } from '@/services/api/client'
import { describeError } from '@/services/auth/errors'

/** Gives a failure a message for the user, as ConfirmDialog shows the message of the error it catches. */
export async function explained<T>(work: Promise<T>, messages?: Partial<Record<ApiErrorCode, string>>): Promise<T> {
  try {
    return await work
  } catch (cause) {
    throw new Error(describeError(cause, messages), { cause })
  }
}
