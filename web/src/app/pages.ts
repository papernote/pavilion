export const pages = {
  files: () => import('@/pages/FilesPage'),
  shared: () => import('@/pages/SharedPage'),
  recent: () => import('@/pages/RecentPage'),
  starred: () => import('@/pages/StarredPage'),
  trash: () => import('@/pages/TrashPage'),
  settings: () => import('@/pages/SettingsPage'),
}

const PRELOAD_DELAY = 1000

/** Loads the main pages shortly after the first one, so that navigation does not wait for code. */
export function schedulePagePreload() {
  const timer = setTimeout(() => {
    for (const load of Object.values(pages)) load().catch(() => undefined)
  }, PRELOAD_DELAY)
  return () => clearTimeout(timer)
}
