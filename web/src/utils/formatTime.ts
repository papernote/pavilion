import { perLanguage } from '@/i18n'

const dateTime = perLanguage(
  (language) => new Intl.DateTimeFormat(language, { dateStyle: 'medium', timeStyle: 'short' }),
)

export function formatDateTime(timestamp: number): string {
  return dateTime().format(timestamp)
}
