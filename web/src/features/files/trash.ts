import { t } from '@/i18n'

const DAY = 86_400_000

/** The server accepts only these. */
export const TRASH_DAYS = [1, 7, 30, 90] as const

/** How long an item stays in the trash, or null outside the trash. */
export function describeTimeLeft(trashedAt: number | null, days: number, now = Date.now()): string | null {
  if (trashedAt === null) return null
  const count = Math.ceil((trashedAt + days * DAY - now) / DAY)
  return count > 0 ? t('files.trashDaysLeft', { count }) : t('files.trashDeletedSoon')
}
