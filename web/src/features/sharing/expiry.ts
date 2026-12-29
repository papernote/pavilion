import { t } from '@/i18n'

const DAY = 86_400_000
const SOON_DAYS = 3
const PRESETS = [1, 7, 30, 90, 365]

export interface Expiry {
  /** A number of days, "never" or "date". */
  choice: string
  /** Local calendar day as YYYY-MM-DD, used with "date". */
  date: string
}

/** A maximum of 0 means that there is no limit. */
export function expiryOptions(maxDays = 0): { value: string; label: string }[] {
  const allowed = PRESETS.filter((count) => maxDays === 0 || count < maxDays)
  const options = allowed.map((count) => ({ value: String(count), label: t('sharing.expiryInDays', { count }) }))
  if (maxDays > 0) options.push({ value: String(maxDays), label: t('sharing.expiryInDaysLongest', { count: maxDays }) })
  options.push({ value: 'date', label: t('sharing.expiryOnDate') })
  if (maxDays === 0) options.push({ value: 'never', label: t('sharing.expiryNever') })
  return options
}

export const defaultExpiry = (wantedDays: number, maxDays = 0): Expiry => ({
  choice: String(maxDays > 0 ? Math.min(wantedDays, maxDays) : wantedDays),
  date: '',
})

/** Null means that it never expires. */
export function expiryTime({ choice, date }: Expiry, now = Date.now()): number | null {
  if (choice === 'never') return null
  if (choice === 'date') return new Date(`${date}T23:59:59`).getTime()
  return now + Number(choice) * DAY
}

/** Returns why the expiry cannot be used, or null. */
export function expiryProblem(expiry: Expiry, maxDays = 0, now = Date.now()): string | null {
  if (expiry.choice !== 'date') return null
  const time = expiryTime(expiry, now)
  if (time === null || Number.isNaN(time)) return t('sharing.expiryDateMissing')
  if (time <= now) return t('sharing.expiryDatePast')
  if (maxDays > 0 && time > now + maxDays * DAY) return t('sharing.expiryTooLong', { count: maxDays })
  return null
}

export const hasExpired = (expiresAt: number | null, now = Date.now()) => expiresAt !== null && expiresAt <= now

export const expiresSoon = (expiresAt: number | null, now = Date.now()) =>
  expiresAt !== null && expiresAt > now && expiresAt <= now + SOON_DAYS * DAY
