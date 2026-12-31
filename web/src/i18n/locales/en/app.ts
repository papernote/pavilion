/** Navigation, start and updates of the application. */
export const app = {
  noConnection: 'No connection to your server',
  notStarted: 'Pavilion could not start',
  filesNotOffline:
    'Your files are on the server and are not available offline. Try again when you are connected.',
  notSignedOut: 'You are not signed out yet',
  notSignedOutDescription:
    'Your files are locked here, but the server could not be reached to end the session. Until then, anyone who uses this browser can open your files again.',

  updated: 'Pavilion was updated',
  pageNotOpened: 'This page could not be opened',
  reload: 'Reload',
  // What to do after an update, alone or after the possible reason
  openLinkAgain: 'Open the link you received again.',
  waitThenReload: 'Work is still in progress. Wait for it to finish, then reload.',
  reloadToContinue: 'Reload to continue.',
  pageNotOpenedReason: 'The connection may be lost, or Pavilion was updated. {advice}',

  pageNotFound: 'Page not found',
  pageNotFoundDescription: 'The address may be wrong, or the page may have moved.',

  accountDeletion:
    'This account and all its files will be deleted on {time}. The administrator {name} scheduled this. Download what you want to keep before then, or ask an administrator to cancel it.',

  accountOf: 'Account of {name}',
  closePanel: 'Close panel',
  collapseSidebar: 'Collapse sidebar',
  expandSidebar: 'Expand sidebar',
  home: 'Pavilion home',
  mainNavigation: 'Main',
  sections: 'Sections',
  skipToContent: 'Skip to content',
  storageOf: '{used} of {total}',

  installCard: 'App',
  install: 'Install',
  installApp: 'Install app',
  installed: 'Pavilion is running as an installed app.',
  installHint: 'Opens Pavilion in its own window. It still needs a connection to your server.',
  installHintIos: 'In Safari, tap Share and then Add to Home Screen. Uploads run only while Pavilion is open.',
  newVersion: 'New version',
  reloadLater: 'You can reload when the current work is finished.',
  reloadToUse: 'Reload to use it.',
  updateReady: 'A new version of Pavilion is ready.',
  updateReadyLater: 'A new version is ready. You can reload when the current work is finished.',
  later: 'Later',
} as const
