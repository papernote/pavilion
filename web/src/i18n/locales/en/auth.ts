export const auth = {
  // Used on several pages
  signIn: 'Sign in',
  recoveryKey: 'Recovery key',
  noAnswer: 'No answer from the server',
  checkAgain: 'Check again',

  // Sign-in page
  signInDetailsMissing: 'Enter your username and password.',
  signInRejected: 'The username or password is not correct.',
  useRecoveryKey: 'Use your recovery key',
  createAnAccount: 'Create an account',
  sessionEnded: 'Your session ended. Sign in again.',
  // Divider between the two ways to sign in
  or: 'or',

  // Second step of the sign-in
  enterCode: 'Enter your code',
  enterCodeDescription: 'Open your authenticator app and type the code it shows for Pavilion.',
  lostAuthenticator: 'Lost your authenticator app? Use your recovery key',

  // Passkeys
  signInWithPasskey: 'Sign in with a passkey',
  passkeyNotRegistered: 'This passkey is not registered here. Sign in with your password.',
  noPasskeysHere: 'Passkeys not configured.',
  passkeyExists: 'This device already holds a passkey for your account.',
  passkeyWrongAddress: 'Passkeys do not work at this address. Open Pavilion at its configured public address.',
  passkeyCancelled: 'No passkey was used. The request was cancelled or timed out.',

  // Signing out during transfers
  signOutTitle: 'Sign out?',
  signOutDuringTransfers: 'Sign out during transfers?',
  transfersStop:
    'Files that are not finished yet stop. Started uploads can be continued after the next sign-in, waiting files have to be selected again.',

  // Choosing a password
  passwordHint: 'At least 12 characters. Several random words work well.',
  repeatPassword: 'Repeat password',
  passwordMismatch: 'The passwords are not the same.',
  passwordUnusual:
    'This password has characters outside the basic English set. Some devices may type or read them differently.',

  // Setup and registration
  createYourAccount: 'Create your account',
  saveRecoveryKey: 'Save your recovery key',
  creatingAccount: 'Creating your account',
  createAccount: 'Create account',
  setupDescription: 'This server has no users yet. The first account becomes the administrator.',
  haveAccount: 'I already have an account',
  usernameTaken: 'This username is already taken. Choose another one.',
  setupTokenWrong: 'The setup token is not correct.',
  inviteInvalid: 'The invite is not valid or has expired.',
  setupKnownAccount:
    'The server says that it is new, but this browser already knows an account here. If you did not set the server up again, do not continue and do not use an old password. Ask the person who runs it.',
  credentialsKept: 'Your password and the recovery key you saved stay the same.',
  setupToken: 'Setup token',
  setupTokenHint: 'The server prints it in its log at start.',
  inviteCode: 'Invite code',
  usernameHint: '3 to 32 characters: letters, digits, dot, dash and underscore.',
  registrationUnknown:
    'Your account may or may not exist now. Keep your password and your recovery key. Checking again is safe and finishes the account if needed. If it keeps failing, try to sign in, or reload this page to start again.',

  // Saving a new recovery key
  recoveryKeyIntro: 'This key is the only way back to your files if you lose access. Never share it.',
  // Content of the downloaded text file; {host} is the address of the server
  recoveryKeyFile:
    'Pavilion recovery key for {host}\n\n{recoveryKey}\n\nKeep this file private and away from the device you use every day.\n',
  downloadAsText: 'Download as text file',
  savedKey: 'I saved it',
  checkKeyIntro:
    'Look at the copy you saved and type these two groups. This makes sure that you can read it later.',
  // A recovery key is written as groups of characters
  keyGroup: 'Group {number} of {total}',
  keyMismatch: 'This does not match the recovery key. Check your saved copy.',
  showKeyAgain: 'Show the key again',

  // Recovery page
  recoverYourAccount: 'Recover your account',
  chooseNewPassword: 'Choose a new password',
  saveNewRecoveryKey: 'Save your new recovery key',
  recoveringAccount: 'Recovering your account',
  recoveryFailed: 'Recovery was not completed',
  recoveryDescription: 'Use this when you forgot your password or lost your authenticator app.',
  recoveryDetailsMissing: 'Enter your username and recovery key.',
  recoveryRejected: 'The username or recovery key is not correct.',
  recoveryRetryRejected:
    'The server accepted neither the new password nor the old recovery key. Wait a moment and check again.',
  recoveryKeyReplaced: 'Your recovery key was replaced in the meantime.',
  backToSignIn: 'Back to sign in',
  recoveryKeyFormat: '8 groups of 4 characters. Spaces, dashes and case do not matter.',
  recoveryWarning:
    'Recovery removes all your other devices, your passkeys and your API tokens, and turns off two-factor sign-in. Your files stay. Nothing changes until the last step.',
  newPassword: 'New password',
  newKeyReplacesOld: 'This key replaces the one you just used. Keep the old one until you are signed in.',
  recoverAccount: 'Recover account',
  recoveryUnknown:
    'Recovery may or may not be complete. Keep both recovery keys and both passwords until you are signed in. Checking again is safe.',
  recoveryFailedAdvice: 'The new recovery key and the new password are not valid. Throw the new key away.',
  startAgain: 'Start again',

  // Unlocking with the password
  unlockFiles: 'Unlock your files',
  enterPasswordFor: 'Enter the password for {username}. This browser then remembers how to open your files.',
  unlock: 'Unlock',

  // Reasons why the files stay locked
  keyChanged: 'The account key has changed',
  keyChangedMessage:
    'The server sent a different account key than the one this browser trusts. Your files were not opened.',
  keyChangedAdvice:
    'This must not happen in normal use. The server may have been tampered with or restored from the wrong data. Do not enter your password or your recovery key until the person who runs this server has explained it.',
  rolledBack: 'The server sent outdated keys',
  rolledBackMessage:
    'The vault key was replaced, but the server sent the old one again. Your files were not opened.',
  rolledBackAdvice:
    'Try again first. If it keeps happening, the server was restored from an old backup or tampered with. Only if the person who runs this server confirms the backup, clear the site data for this address in your browser, sign in and replace the vault key again.',
  otherAccount: 'This is another account',
  otherAccountMessage:
    'The server named a different account than the one this browser knows. Nothing was opened.',
  otherAccountAdvice:
    'Sign out and sign in again with your own username. If it happens again, the server may have been tampered with. If the server was set up again from scratch, clear the site data for this address in your browser first.',
  damaged: 'Your files could not be unlocked',
  damagedMessage: 'The encrypted keys sent by the server could not be opened with your password.',
  damagedAdvice: 'Try again. If it keeps failing, sign out and use your recovery key.',
  noStorage: 'This browser cannot store keys',
  noStorageMessage: 'Pavilion needs to keep a device key in this browser, but the browser refused.',
  noStorageAdvice: 'Leave private browsing or allow site data for this address, then try again.',
} as const
