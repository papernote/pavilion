export const tokens = {
  // List
  title: 'API tokens',
  help: 'Tokens let the command line client and your own programs use your account.',
  empty: 'You have no API tokens.',
  apiDisabled:
    'The external API is switched off on this server. You can create tokens now, but they do not work until an administrator enables it.',
  createToken: 'Create token',

  // Facts about a token, shown one after the other
  owner: 'Owner: {name}.',
  created: 'Created {date}.',
  /** {expiry} is a text such as "Does not expire". */
  expiry: '{expiry}.',
  neverUsed: 'Never used.',
  lastUsed: 'Last used {time}.',
  noDevice: 'No device connected.',
  boundToDevice: 'Bound to a device.',

  // Create
  createTitle: 'Create an API token',
  name: 'Name',
  nameHelp: 'For example the computer that will use it.',
  nameMissing: 'Enter a name.',
  permissions: 'Permissions',
  permissionsHelp: 'Choose only what the program needs.',
  permissionsMissing: 'Choose at least one permission.',
  createdTitle: 'Your API token',
  secretLabel: 'API token',
  secretHelp: 'Copy the token now, it cannot be shown again. Keep it like a password.',

  // Permissions
  readFiles: 'Read files',
  readFilesHelp: 'List folders and download files.',
  writeFiles: 'Write files',
  writeFilesHelp: 'Upload, replace, rename, move and copy files.',
  deleteFiles: 'Delete',
  deleteFilesHelp: 'Move files and folders to the trash, restore them and delete them for good.',
  writeFolders: 'Write folders',
  writeFoldersHelp: 'Create, rename and move folders.',
  readShares: 'Read shares',
  readSharesHelp: 'List shares and download files shared with you.',
  writeShares: 'Write shares',
  writeSharesHelp: 'Look up users, share files and revoke shares.',

  // Revoke
  revoke: 'Revoke',
  revokeItem: 'Revoke {name}',
  revokeToken: 'Revoke token',
  revokeTitle: 'Revoke “{name}”?',
  revokeText: 'Programs that use this token stop working at once. Files they already downloaded stay where they are.',
  /** {link} is the name of the Security section in the settings. */
  revokeOwnDeviceText:
    'The command line device of this token is removed, but it may still hold the vault key. If it was lost or stolen, replace the vault key afterwards under {link}.',
  revokeOtherDeviceText:
    'The command line device of this token is removed, but it may still hold the vault key. If it was lost or stolen, its owner should replace the vault key afterwards.',

  // Command line client
  cliClient: 'Command line client',
  cliConnect: 'Connect a computer',
  /** {command} is the command to type. */
  cliRun: 'Run {command} and paste the token when asked.',
  cliPassword: 'Enter your account password. It unlocks your files on that computer and is not stored there.',
  cliKeepPrivate: 'One token per device. Keep it private.',
} as const
