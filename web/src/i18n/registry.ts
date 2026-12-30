import { en } from './locales/en'
import type { Messages } from './translate'

interface LocaleEntry {
  /** The language's own name for itself. */
  name: string
  load: () => Promise<Messages>
}

export const DEFAULT_LOCALE = 'en'

/** Keys are BCP 47 tags; import() keeps each catalog in its own chunk. */
export const locales: Readonly<Record<string, LocaleEntry>> = {
  en: { name: 'English', load: () => Promise.resolve(en) },
}
