import { UserError } from '@/features/files/errors'
import { describeError as describeAccountError } from '@/services/auth/errors'

/** Dialogs of vaults check passwords and change files, so both kinds of errors occur. */
export const describeSafeError = (error: unknown): string =>
  error instanceof UserError ? error.message : describeAccountError(error)
