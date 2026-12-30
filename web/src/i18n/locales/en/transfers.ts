/** Uploads and downloads. */
export const transfers = {
  // Question about a file whose name is taken
  alreadyExists: '"{name}" already exists',
  conflictFile: 'The old version goes to the trash.',
  conflictFolder: 'A folder with this name already exists here.',
  skip: 'Skip',
  keepBoth: 'Keep both',
  replace: 'Replace',
  sameForAll: 'Do the same for all files of this upload',

  // Menu for adding files
  new: 'New',
  newFolder: 'New folder',
  uploadFiles: 'Upload files',
  uploadFolder: 'Upload folder',
  filesToUpload: 'Files to upload',
  folderToUpload: 'Folder to upload',

  // Dropping files on the window
  dropTo: 'Drop to upload to {folder}',
  dropToMyFiles: 'Drop to upload to My Files',
  dropToThisFolder: 'Drop to upload to this folder',
  unreadableItems: {
    one: '{count} item could not be read by the browser.',
    other: '{count} items could not be read by the browser.',
  },

  // Files sent from another app through the share menu of the device
  saveShared: { one: 'Upload {count} shared file', other: 'Upload {count} shared files' },
  uploadHere: 'Upload here',

  // State of one transfer
  amount: '{part} of {size}',
  connectionProblem: 'Connection problem, trying again',
  waitingForConnection: 'Waiting for a connection',
  waiting: 'Waiting',
  preparing: 'Preparing',
  needsDecision: 'Needs a decision',
  finishing: 'Finishing',
  uploaded: 'Uploaded, {size}',
  uploadedReplaced: 'Uploaded, {size}. The old version is in the trash.',
  skipped: 'Skipped, not uploaded',
  uploadFailed: 'Upload failed',
  interrupted: 'Interrupted at {part} of {size}. Select the file from {date} again to continue.',
  unfinishedUpload: 'Unfinished upload',
  downloaded: 'Downloaded, {size}',
  downloadFailed: 'Download failed',

  // Controls of one transfer; {name} is a file name
  selectFile: 'Select file',
  fileToContinue: 'File to continue {name}',
  progressOf: 'Progress of {name}',
  tryItemAgain: 'Try {name} again',
  discard: 'Discard',
  discardItem: 'Discard {name}',
  cancelItem: 'Cancel {name}',

  // Panel with all transfers
  transfers: 'Transfers',
  uploadingFiles: { one: 'Uploading {count} file', other: 'Uploading {count} files' },
  downloadingFiles: { one: 'Downloading {count} file', other: 'Downloading {count} files' },
  transferringFiles: { one: 'Transferring {count} file', other: 'Transferring {count} files' },
  needAttention: { one: '{count} transfer needs attention', other: '{count} transfers need attention' },
  needAttentionSkipped: {
    one: '{count} transfer needs attention, {skipped} skipped',
    other: '{count} transfers need attention, {skipped} skipped',
  },
  finished: 'Transfers finished',
  finishedSkipped: { other: 'Transfers finished, {count} skipped' },
  more: { other: '{count} more' },
  clear: 'Clear',
  totalProgress: 'Total progress',
  percent: '{value}%',
  collapse: 'Collapse transfers',
  expand: 'Expand transfers',

  continuingUploads: {
    one: '{count} upload continues in the background.',
    other: '{count} uploads continue in the background.',
  },
  lostUploads: {
    one: '{count} file was not uploaded because your session ended. Add it again.',
    other: '{count} files were not uploaded because your session ended. Add them again.',
  },

  // Becomes part of a stored file name, as in "report (replaced 2025-01-31 10.20.30).pdf"; keep it short and without slashes
  replacedLabel: 'replaced {time}',

  // Upload errors
  changedDuringUpload: 'The file changed during the upload. Select it again.',
  unconfirmed: 'The server did not confirm the upload, so the file may already be stored. Try again to check.',
  notAccepted: 'The server did not accept the upload. Try again.',
  notReadable: 'The file changed or cannot be read any more. Select it again.',
  selectAgain: 'Select the file again.',
  runningElsewhere: 'This upload is already running in another tab.',
  replacedFileDeleted: 'The file to replace was deleted. Try again to upload it as a new file.',
  changedElsewhere: 'The file was changed somewhere else during the upload. Try again to decide what to keep.',
  folderDeleted: 'The destination folder was deleted. Upload the file to another folder.',
  cannotResume: 'This upload can no longer be resumed.',
  notSameFile: 'This is not the same file, or it has changed since the upload started.',

  // Download errors
  noSpace: 'There is not enough space on this device.',
  savingNotAllowed: 'The browser did not allow saving the file.',
  foldersUnsupported: 'This browser cannot download folders. Select the files instead.',
  folderNotAllowed: 'The browser did not allow access to this folder.',
  tooLargeForBrowser:
    'This browser can download files up to {size}. Use a current version of Chrome, Edge or Firefox, or the Pavilion command line client.',
  tooManyNamed: 'There are too many files named "{name}" in this folder.',
  nothingReadable: 'There is nothing readable to download.',
  nestedTooDeeply: 'The folders are nested too deeply for a ZIP file.',
  // {problem} is a complete sentence
  fileProblem: '"{name}": {problem}',
  // File name of a download with several items; keep the ending
  archiveName: 'Pavilion files.zip',
} as const
