import { t } from '@/i18n'

/** The API has one code for all limits, so only the server's message tells them apart. */
export function quotaMessage(serverMessage: string): string {
  if (/unfinished uploads/i.test(serverMessage)) return t('errors.quotaUploads')
  if (/files and folders/i.test(serverMessage)) return t('errors.quotaItems')
  if (/storage space/i.test(serverMessage)) return t('errors.quotaStorage')
  return t('errors.quotaOther')
}
