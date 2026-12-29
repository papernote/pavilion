import { useSyncExternalStore } from 'react'
import { en } from './locales/en'
import { formatLanguage, matchLocale } from './match'
import { DEFAULT_LOCALE, locales } from './registry'
import { createTranslator, type Messages, type Translate, type Translator } from './translate'

export type { MessageKey, PlainMessageKey, Translate } from './translate'

export const LOCALE_STORAGE_KEY = 'pavilion-locale'

interface ActiveLocale extends Translator {
  locale: string
  /** Language tag for Intl formatters. */
  language: string
}

function activate(locale: string, messages: Messages): ActiveLocale {
  const language = formatLanguage(locale, navigator.languages)
  return { locale, language, ...createTranslator(messages, language) }
}

let active = activate(DEFAULT_LOCALE, en)
let latestRequest = 0
const listeners = new Set<() => void>()

const getActive = () => active

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

async function switchTo(locale: string): Promise<boolean> {
  const entry = Object.hasOwn(locales, locale) ? locales[locale] : undefined
  if (!entry) return false
  const request = ++latestRequest
  const messages = await entry.load()
  // A later choice wins, even if its catalog arrives first.
  if (request !== latestRequest) return false
  active = activate(locale, messages)
  document.documentElement.lang = locale
  for (const listener of listeners) listener()
  return true
}

function storedLocale(): string | null {
  try {
    return localStorage.getItem(LOCALE_STORAGE_KEY)
  } catch {
    return null
  }
}

/** Applies the stored choice or the browser's language; English stays if the catalog cannot be loaded. */
export async function startLocale(): Promise<void> {
  const stored = storedLocale()
  const preferred = stored ? [stored, ...navigator.languages] : navigator.languages
  await switchTo(matchLocale(preferred, Object.keys(locales)) ?? DEFAULT_LOCALE).catch(() => false)
}

/** Rejects if the catalog cannot be loaded; the current language then stays. */
export async function setLocale(locale: string): Promise<void> {
  if (!(await switchTo(locale))) return
  try {
    localStorage.setItem(LOCALE_STORAGE_KEY, locale)
  } catch {
    // Storage can be unavailable in private windows; the choice then lasts for this visit.
  }
}

/** For code outside components. Components use useT, so that they follow a change of the language. */
export const t: Translate = (key, ...params) => active.t(key, ...params)

export const currentLanguage = () => active.language

/** Keeps one costly Intl object and replaces it when the language changes. */
export function perLanguage<T>(create: (language: string) => T): () => T {
  let cached: { language: string; value: T } | undefined
  return () => {
    if (cached?.language !== active.language) cached = { language: active.language, value: create(active.language) }
    return cached.value
  }
}

export const hasLocaleChoice = () => Object.keys(locales).length > 1

export const useActiveLocale = () => useSyncExternalStore(subscribe, getActive)

export const useT = (): Translate => useActiveLocale().t
