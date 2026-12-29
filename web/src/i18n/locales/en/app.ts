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
  goToFiles: 'Go to My Files',

  accountOf: 'Account of {name}',
  closeNavigation: 'Close navigation',
  closePanel: 'Close panel',
  collapseSidebar: 'Collapse sidebar',
  expandSidebar: 'Expand sidebar',
  home: 'Pavilion home',
  mainNavigation: 'Main',
  navigation: 'Navigation',
  openNavigation: 'Open navigation',
  sections: 'Sections',
  skipToContent: 'Skip to content',
  storage: 'Storage',
  storageOf: '{used} of {total}',

  navFiles: 'My Files',
  // Below an icon on phones, where space is short
  navFilesShort: 'Files',
  navShared: 'Shared',
  navRecent: 'Recent',
  navStarred: 'Starred',
  navTrash: 'Trash',
  navAdmin: 'Administration',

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
