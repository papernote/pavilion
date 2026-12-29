import { perLanguage } from '@/i18n'

const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']

const whole = perLanguage((language) => new Intl.NumberFormat(language, { maximumFractionDigits: 0 }))
const decimal = perLanguage((language) => new Intl.NumberFormat(language, { maximumFractionDigits: 1 }))

export function formatBytes(bytes: number) {
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  const numbers = unit === 0 || value >= 100 ? whole() : decimal()
  return `${numbers.format(value)} ${units[unit] ?? ''}`
}
