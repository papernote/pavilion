import { t } from '@/i18n'

const DAY = 86_400_000

/** The server accepts only these, and 0 for never where the administrator allows it. */
export const TRASH_DAYS = [1, 7, 30, 90] as const

/** How long an item stays in the trash, or null outside the trash and when it is kept forever. */
export function describeTimeLeft(trashedAt: number | null, days: number, now = Date.now()): string | null {
  if (trashedAt === null || days === 0) return null
  const count = Math.ceil((trashedAt + days * DAY - now) / DAY)
  return count > 0 ? t('files.trashDaysLeft', { count }) : t('files.trashDeletedSoon')
}
