export const errors = {
  generic: 'Something went wrong. Try again.',
  genericShort: 'Something went wrong.',
  genericTitle: 'Something went wrong',
  displayFailed: 'This part of Pavilion could not be displayed.',
  languageNotLoaded: 'The language could not be loaded. Check your connection and try again.',

  network: 'The server could not be reached. Check your connection and try again.',
  offline: 'You are offline. Try again when you are connected.',
  unauthorized: 'Your session has ended. Sign in again.',
  deviceRequired: 'This browser is no longer registered. Enter your password again.',
  totpRequired: 'Enter the code from your authenticator app.',
  totpInvalid: 'The code is not correct or was already used. Enter the current one.',
  csrf: 'Your session changed in another tab. Try again.',
  notFound: 'This no longer exists. It may have been removed already.',
  conflict: 'Something changed in the meantime. Try again.',
  badRequest: 'The server did not accept this input.',
  forbidden: 'This is not allowed.',
  externalApiDisabled: 'The administrator has turned off the external API.',
  tooLarge: 'This is larger than the server allows.',
  invalidResponse: 'Unexpected answer from the server. Try again later.',
  internal: 'The server had a problem. Try again later.',
  serverFull:
    'The disk of the server is full. Discard unfinished uploads, empty the trash or ask the administrator to free space.',
  tooManyAttempts: 'Too many attempts. Wait a little and try again.',
  tooManyAttemptsFor: 'Too many attempts. Try again in {time}.',

  quotaUploads: 'You have too many unfinished uploads. Finish or discard some of them and try again.',
  quotaItems:
    'Your account holds as many files and folders as the server allows. Delete some of them permanently to continue.',
  quotaStorage: 'There is not enough storage space left. Delete files and empty the trash to make room.',
  quotaOther: 'Your account has reached a limit of this server.',

  fileTooLarge: 'This file is larger than the server allows.',
  itemNotFound: 'This item no longer exists.',
  contentGone:
    'The contents of this file are missing on the server, although its entry still exists. Ask the administrator, or upload the file again.',
  itemConflict: 'This item was changed somewhere else. Try again.',
  tooManyRequests: 'Too many requests. Wait a moment and try again.',
  requestFailed: 'The server could not complete the request. Try again later.',
  dataCheckFailed: 'The data did not pass its security check. It may be damaged or altered.',

  wrongPassword: 'The password is not correct.',
  invalidRecoveryKey:
    'A recovery key has 8 groups of 4 letters and digits. Check for missing or mistyped characters.',
  vaultChanged: 'Your account keys were changed on another device in the meantime. This change was not applied.',
  wrongAccount: 'The server answered with another account than yours. Nothing was opened.',
  notSent: 'Your encrypted keys could not be prepared, so nothing was changed.',
  noDeviceKey: 'This browser no longer has its device key. Sign out, sign in with your password and try again.',
  keyStorage:
    'This browser does not allow Pavilion to store its device key. Private windows and blocked site data cause this.',
  passwordTooShort: { other: 'Use at least {count} characters.' },
  passwordCharacters: 'The password contains characters that cannot be used.',
  pinnedKeyMismatch:
    'The account key sent by the server is not the one this browser trusts. Nothing was opened.',
  vaultRolledBack: 'The server sent older keys than this browser has already used. Nothing was opened.',
  newerVersion: 'This data was written by a newer version of Pavilion. Reload the page to update.',
  keysNotOpened: 'The encrypted keys sent by the server could not be opened.',
  vaultLocked: 'Your vault is locked. Sign in again.',
} as const
