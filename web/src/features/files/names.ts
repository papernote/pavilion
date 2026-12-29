import { t } from '@/i18n'
import { isValidName } from '@/services/crypto'

const MAX_LENGTH = 255
/** Characters that change the writing direction or are invisible, except the joiners that scripts and emoji need. */
const DISGUISING = /[\u00AD\u061C\u180E\u200B\u200E\u200F\u2028-\u202E\u2060-\u206F\uFEFF\uFFF9-\uFFFB]/g

/** Names that differ only in case or Unicode form collide on many systems, so they count as equal. */
export const nameKey = (name: string) => name.normalize('NFC').toLowerCase()

/** Returns why a typed name is not usable, or null. */
export function nameProblem(name: string): string | null {
  if (name.trim() === '') return t('files.nameMissing')
  if (name === '.' || name === '..') return t('files.nameReserved')
  // eslint-disable-next-line no-control-regex
  if (/[/\\\u0000]/.test(name)) return t('files.nameCharacters')
  if (!isValidName(name)) return t('files.nameTooLong', { count: MAX_LENGTH })
  return null
}

export function splitName(name: string): { stem: string; extension: string } {
  const dot = name.lastIndexOf('.')
  if (dot <= 0 || name.length - dot > 16) return { stem: name, extension: '' }
  return { stem: name.slice(0, dot), extension: name.slice(dot) }
}

function truncate(text: string, length: number) {
  return Array.from(text).slice(0, Math.max(1, length)).join('')
}

/** Adds a number to the name until it is not in the set of name keys. */
export function uniqueName(name: string, taken: Pick<ReadonlySet<string>, 'has'>): string {
  if (!taken.has(nameKey(name))) return name
  const { stem, extension } = splitName(name)
  for (let number = 1; ; number++) {
    const suffix = ` (${number})${extension}`
    const candidate = truncate(stem, MAX_LENGTH - Array.from(suffix).length) + suffix
    if (!taken.has(nameKey(candidate))) return candidate
  }
}

/** Adds a remark before the extension and shortens the rest where needed. */
export function labelledName(name: string, label: string): string {
  const { stem, extension } = splitName(name)
  const suffix = ` (${label})${extension}`
  return truncate(stem, MAX_LENGTH - Array.from(suffix).length) + suffix
}

/** Makes a name from the local file system acceptable to every client. */
export function toStoredName(name: string): string {
  // eslint-disable-next-line no-control-regex
  const clean = name.replace(/\p{Surrogate}/gu, '\uFFFD').replace(/[/\\\u0000]/g, '_')
  if (clean === '' || clean === '.' || clean === '..') return '_'
  const { stem, extension } = splitName(clean)
  return truncate(stem, MAX_LENGTH - Array.from(extension).length) + extension
}

/** Makes a decrypted, and therefore untrusted, name safe to write to a local folder. */
export function toLocalName(name: string): string {
  const visible = name.replace(DISGUISING, '')
  // eslint-disable-next-line no-control-regex
  const clean = visible.replace(/[\u0000-\u001F\u007F-\u009F<>:"/\\|?*]/g, '_').replace(/[. ]+$/, '_')
  const reserved = /^(?:con|prn|aux|nul|com\d|lpt\d)(?:\.|$)/i.test(clean)
  return clean === '' || reserved ? `_${clean}` : clean
}

/** Hides control and text direction characters that could disguise a file extension. */
export function toDisplayName(name: string): string {
  // eslint-disable-next-line no-control-regex
  return name.replace(DISGUISING, '\uFFFD').replace(/[\u0000-\u001F\u007F-\u009F]/g, '\uFFFD')
}
