export class CryptoError extends Error {
  override name = 'CryptoError'
}

export class UnsupportedVersionError extends CryptoError {
  override name = 'UnsupportedVersionError'
}

export class UnsupportedAlgorithmError extends CryptoError {
  override name = 'UnsupportedAlgorithmError'
}

export class FormatError extends CryptoError {
  override name = 'FormatError'
}

export class DecryptionError extends CryptoError {
  override name = 'DecryptionError'
}

export class IntegrityError extends CryptoError {
  override name = 'IntegrityError'
}

export class KdfParametersError extends CryptoError {
  override name = 'KdfParametersError'
}

export class PinnedKeyMismatchError extends CryptoError {
  override name = 'PinnedKeyMismatchError'
}

/** The server sent an older vault than this browser has already opened. */
export class VaultRollbackError extends CryptoError {
  override name = 'VaultRollbackError'

  constructor() {
    super('The vault is older than the last one opened here')
  }
}

/** A username and a user ID that this browser knows from different accounts. */
export class AccountNameMismatchError extends CryptoError {
  override name = 'AccountNameMismatchError'

  constructor() {
    super('The username belongs to another account')
  }
}

type PasswordProblem = 'too-short' | 'invalid-unicode'

export class PasswordError extends CryptoError {
  override name = 'PasswordError'
  readonly problem: PasswordProblem
  readonly minLength: number

  constructor(problem: PasswordProblem, minLength = 0) {
    super(`Password rejected: ${problem}`)
    this.problem = problem
    this.minLength = minLength
  }
}
