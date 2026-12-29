import { en } from './locales/en'
import type { Messages } from './translate'

export interface LocaleEntry {
  /** The language's own name for itself. */
  name: string
  load: () => Promise<Messages>
}

export const DEFAULT_LOCALE = 'en'

/** Keys are BCP 47 tags. Load translations with import(), so that each is a chunk of its own. */
export const locales: Readonly<Record<string, LocaleEntry>> = {
  en: { name: 'English', load: () => Promise.resolve(en) },
}
