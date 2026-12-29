export const settings = {
  // Page
  sections: 'Settings sections',
  profile: 'Profile',
  security: 'Security',
  devices: 'Devices',
  apiTokens: 'API tokens',
  activity: 'Activity',

  // Profile
  role: 'Role',
  roleAdmin: 'Administrator',
  roleUser: 'User',
  storage: 'Storage',
  appearance: 'Appearance',
  savedInBrowser: 'Saved in this browser.',
  animations: 'Animations',
  fingerprint: 'Account fingerprint',
  fingerprintHelp: 'Others can compare this code to check that it is you.',

  // Security
  passwordAndRecovery: 'Password and recovery',
  passwordHelp: 'Signs you in and unlocks your files on new devices.',
  change: 'Change',
  replace: 'Replace',
  recoveryKey: 'Recovery key',
  recoveryKeyHelp: 'Gets you back in without your password or authenticator app.',
  vaultKey: 'Vault key',
  vaultKeyHelp:
    'Use this after you removed a lost or stolen device, or if someone may have seen your recovery key. All your other devices are removed.',
  currentPassword: 'Current password',
  checkAgain: 'Check again',
  finish: 'Finish',
  recoveryKeyNotActivated:
    'The new recovery key was not activated. Throw it away. The last one you activated still counts.',
  oldKeyWorksUntilFinish: 'Your old key works until you finish. If you close this window now, throw this new key away.',
  keysChangedMeanwhile: 'Your account keys changed in the meantime. Wait a moment and check again.',

  // Change password
  changePassword: 'Change password',
  changePasswordEffects:
    'Your other browsers are signed out. Your files, your recovery key and your command line devices do not change.',
  newPassword: 'New password',
  changePasswordSending: 'Changing your password',
  changePasswordUnknown:
    'The server did not answer, so the change may or may not be done. Remember both passwords until you have checked again.',
  changePasswordDone: 'Your password was changed. Use the new one from now on.',

  // Replace recovery key
  replaceRecoveryKey: 'Replace recovery key',
  replaceRecoveryKeyEffects:
    'You get a new recovery key. The old one stops working once you have confirmed that you saved the new one.',
  replaceRecoveryKeyWarning:
    'If someone may have seen the old one, this is not enough. Replace the vault key instead, which also gives you a new recovery key.',
  replaceRecoveryKeySending: 'Replacing your recovery key',
  replaceRecoveryKeyUnknown:
    'The server did not answer, so either key may be the valid one. Keep both recovery keys until you have checked again.',
  replaceRecoveryKeyDone: 'The new recovery key is active. You can destroy the old one.',

  // Replace vault key
  replaceVaultKey: 'Replace vault key',
  replaceVaultKeyWhen:
    'Do this after a device was lost or removed, or when someone may have seen your recovery key. If someone may know your password, change it first. This has these effects:',
  replaceVaultKeyEffectDevices:
    'All your other devices are removed. Browsers need your password again, command line devices a new API token.',
  replaceVaultKeyEffectRecoveryKey: 'You get a new recovery key, and the old one stops working.',
  replaceVaultKeyEffectPassword: 'Your password stays the same.',
  replaceVaultKeyLimits:
    'This protects files you add from now on. Someone who already had your old key may keep what they could open before, including later versions of those files. Upload a file again as a new file to shut them out.',
  replaceVaultKeySending: 'Sealing your keys again. Keep this page open.',
  replaceVaultKeyUnknown:
    'The server did not answer, so the change may or may not be done. Keep both recovery keys and this page open, and check again.',
  replaceVaultKeyDone:
    'The new vault key is active, and so is the new recovery key. Sign in again on your other devices.',

  // Two-factor sign-in
  twoFactor: 'Two-factor sign-in',
  twoFactorHelp: 'Asks for a code from your phone after your password. Passkeys do not need a code.',
  authenticatorApp: 'Authenticator app',
  twoFactorOn: 'On. Every sign-in with your password needs a code.',
  twoFactorOff: 'Off. Your password alone is enough to sign in.',
  turnOn: 'Turn on',
  turnOff: 'Turn off',
  twoFactorTurnOn: 'Turn on two-factor sign-in',
  twoFactorTurnOff: 'Turn off two-factor sign-in',
  twoFactorTurnOnTitle: 'Turn on two-factor sign-in',
  twoFactorScan: 'Scan this code with an authenticator app, or type the secret into it.',
  twoFactorQrCode: 'QR code for your authenticator app',
  twoFactorSecret: 'Secret',
  twoFactorEnterCode: 'Then enter the code that the app shows, and your password.',
  twoFactorLost:
    'If you lose the app, your recovery key gets you back in. Make sure that you still have it.',
  twoFactorTurnedOn: 'Two-factor sign-in is on',
  twoFactorTurnOffTitle: 'Turn off two-factor sign-in?',
  twoFactorTurnOffText: 'Your password alone is then enough to sign in and to open your files on a new device.',
  twoFactorTurnedOff: 'Two-factor sign-in is off',
  twoFactorConflict: 'This was already changed, maybe in another window. Close this dialog to see the current state.',

  // Passkeys
  passkeys: 'Passkeys',
  passkeysHelp: 'Sign in without your password. New browsers still ask for it once to unlock your files.',
  addPasskey: 'Add passkey',
  addPasskeyTitle: 'Add a passkey',
  addPasskeyHelp: 'Your browser then asks you to create the passkey.',
  passkeyName: 'Name',
  noPasskeys: 'You have no passkeys.',
  passkeysUnsupported: 'This browser does not support passkeys.',
  passkeyNeverUsed: 'Added {time}, never used',
  passkeyLastUsed: 'Last used {time}',
  removeItem: 'Remove {name}',
  removePasskeyTitle: 'Remove passkey “{name}”?',
  removePasskeyText: 'It can no longer be used to sign in. Delete it from your device or password manager as well.',

  // Devices
  devicesHelp: 'These devices can open your files. A device is added when you sign in on it with your password.',
  noDevices: 'You have no devices.',
  lastSeen: 'Last seen {time}',
  lastSeenFrom: 'Last seen {time} from {address}',
  thisDevice: 'This device',
  commandLine: 'Command line',
  removeDevice: 'Remove device',
  removeDeviceTitle: 'Remove “{name}”?',
  /** {link} is the name of the Security section. */
  removeOtherDeviceText:
    'It is signed out and can no longer load your files. It may still hold your vault key. If the device was lost or stolen, replace the vault key afterwards under {link}.',
  removeThisDeviceText:
    'You are signed out here and this browser forgets its key. To use it again, sign in with your password.',

  // Signed-in browsers
  sessions: 'Signed-in browsers',
  sessionsHelp: 'Signing out a browser does not remove it from your devices.',
  noSessions: 'No other browser is signed in.',
  thisBrowser: 'This browser',
  signOutItem: 'Sign out {browser}',
  signOutHereTitle: 'Sign out here?',
  signOutOtherTitle: 'Sign out this browser?',
  signOutText: 'The browser needs your password or a passkey to sign in again. It stays in your devices.',

  // Account activity
  accountActivity: 'Account activity',
  accountActivityHelp: 'Not you? Change your password, remove unknown devices, then replace the vault key.',
  noActivity: 'No activity yet.',
  eventFrom: '{time} from {address}',

  // Names of events in the activity and security logs
  eventAccountRecovered: 'Account recovered',
  eventBackupCreated: 'Database backup created',
  eventCredentialCheckFailed: 'Wrong password entered',
  eventDeviceRegistered: 'Device added',
  eventDeviceRemoved: 'Device removed',
  eventInviteCreated: 'Invite created',
  eventInviteDeleted: 'Invite deleted',
  eventLogin: 'Signed in',
  eventLoginFailed: 'Sign-in failed',
  eventLogout: 'Signed out',
  eventPasskeyAdded: 'Passkey added',
  eventPasskeyCloneSuspected: 'A passkey may have been copied',
  eventPasskeyFailed: 'Passkey sign-in failed',
  eventPasskeyLogin: 'Signed in with a passkey',
  eventPasskeyRemoved: 'Passkey removed',
  eventPasswordChanged: 'Password changed',
  eventRecoveryFailed: 'Recovery failed',
  eventRecoveryKeyChanged: 'Recovery key replaced',
  eventRecoveryStarted: 'Recovery key accepted',
  eventRegister: 'Account created',
  eventSessionRevoked: 'A browser was signed out',
  eventSettingsChanged: 'Server settings changed',
  eventShareCreated: 'Share created',
  eventShareRemoved: 'Received share removed',
  eventShareRevoked: 'Share revoked',
  eventTokenCreated: 'API token created',
  eventTokenDeleted: 'API token deleted',
  eventTotpDisabled: 'Two-factor sign-in turned off',
  eventTotpEnabled: 'Two-factor sign-in turned on',
  eventTotpFailed: 'Wrong two-factor code entered',
  eventUserUpdated: 'User changed',
  eventVaultRotated: 'Vault key replaced',
} as const
