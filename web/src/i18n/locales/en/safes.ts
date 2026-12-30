/** Vaults, which the code calls safes. */
export const safes = {
  vault: 'Vault',
  typeLocked: 'Vault, locked',
  typeUnlocked: 'Vault, unlocked',
  unreadable: 'Unreadable vault',
  loadFailed: 'Your vaults could not be loaded.',
  notFound: 'Vault not found',
  notFoundHint: 'It may have been deleted.',

  // Creating a vault
  newVault: 'New vault',
  newVaultHint: 'A vault has a password of its own. The server sees only how much it holds, not which files or folders are inside.',
  password: 'Vault password',
  noRecovery: 'If you forget this password, everything in the vault is lost. Your recovery key and the administrator cannot open it.',
  understood: 'I understand that nobody can reset this password',
  sameAsAccount: 'Use a different password than for your account.',

  // Unlocking and locking
  unlock: 'Unlock',
  unlockNamed: 'Unlock {name}',
  autoLocked: 'Your vault was locked, because it was not used for 5 minutes.',
  lostUploads: {
    one: '{count} file could not be saved to your vault before it was locked. Add it again.',
    other: '{count} files could not be saved to your vault before it was locked. Add them again.',
  },
  unlockHint: 'Enter the password of this vault. It locks again after 5 minutes without activity.',
  finishingTransfers: 'Transfers into or out of this vault are still finishing. Its key is removed as soon as they are done.',
  lockNow: 'Lock now',
  closed: 'The vault is locked. Unlock it and try again.',
  unlockToDrop: 'Unlock the vault before you add files.',
  oldVersion:
    'The server returned an older version of this vault than you have seen here before. Newer changes may be missing. Ask the person who runs this server whether it was restored from a backup.',
  rolledBack: 'The server returned an older version of this vault, so nothing was changed. Lock the vault and open it again.',

  // Contents
  empty: 'This vault is empty',
  emptyHint: 'Drop files here or use the New button. You can also move files here from My Files.',
  search: 'Search this vault',
  more: 'Vault options',
  folderGone: 'This folder no longer exists in the vault.',
  intoItself: 'A folder cannot be moved into itself.',
  blocksLost: 'The server no longer has all parts of this file. Upload it again.',
  full: 'The vault holds as many files as it can. Create another vault for more.',
  deleteWarning: 'Items in a vault have no trash. They are deleted at once and cannot be restored.',
  deleted: { one: '{count} item deleted from the vault', other: '{count} items deleted from the vault' },

  // Managing a vault
  rename: 'Rename vault',
  changePassword: 'Change vault password',
  currentPassword: 'Current vault password',
  newPassword: 'New vault password',
  passwordChanged: 'The vault password was changed.',
  deleteVault: 'Delete vault',
  deleteVaultWarning: 'This deletes the vault with everything in it. Nothing can be restored.',
  deleteLocked: 'This vault is locked, so you cannot check what is in it. To delete it anyway, type its name: {name}',
  vaultName: 'Vault name',
  accountPassword:'Password of your account',
  vaultDeleted: 'The vault was deleted.',

  // Moving files into a vault
  moveWarning:
    'Your browser encrypts everything again and then deletes the originals without using the trash. Existing shares of these items end. Until that is done, both copies use storage and this page has to stay open.',
  moveDone: 'Moved to the vault',
  moveKept: {
    one: '{count} item stayed in My Files, because it was changed, could not be moved or still holds other items.',
    other: '{count} items stayed in My Files, because they were changed, could not be moved or still hold other items.',
  },
} as const
