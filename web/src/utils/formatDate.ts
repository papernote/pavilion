import { perLanguage, t } from '@/i18n'

const dateFormat = perLanguage((language) => new Intl.DateTimeFormat(language, { dateStyle: 'medium' }))
const dateTimeFormat = perLanguage(
  (language) => new Intl.DateTimeFormat(language, { dateStyle: 'medium', timeStyle: 'short' }),
)

function format(formatter: Intl.DateTimeFormat, time: number) {
  const date = new Date(time)
  return Number.isNaN(date.getTime()) ? t('common.unknown') : formatter.format(date)
}

export const formatDate = (time: number) => format(dateFormat(), time)
export const formatDateTime = (time: number) => format(dateTimeFormat(), time)
