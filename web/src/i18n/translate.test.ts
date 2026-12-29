import { describe, expect, it } from 'vitest'
import { en } from './locales/en'
import { formatLanguage, matchLocale } from './match'
import { locales } from './registry'
import { createTranslator, type Message, type Messages, type Namespace } from './translate'

const withItems = (items: Messages['common']['items']): Messages => ({ ...en, common: { ...en.common, items } })

describe('createTranslator', () => {
  const { t, parts } = createTranslator(en, 'en')

  it('fills placeholders', () => {
    expect(t('common.cancel')).toBe('Cancel')
    expect(t('common.usedOf', { used: '1 GB', total: '2 GB' })).toBe('1 GB of 2 GB used')
  })

  it('does not interpret placeholders inside values', () => {
    expect(t('common.usedOf', { used: '{total}', total: '$&' })).toBe('{total} of $& used')
  })

  it('selects plural forms and formats counts', () => {
    expect(t('common.items', { count: 0 })).toBe('0 items')
    expect(t('common.items', { count: 1 })).toBe('1 item')
    expect(t('common.items', { count: 1234 })).toBe('1,234 items')
  })

  it('follows the plural rules and number format of the language', () => {
    const polish = createTranslator(
      withItems({ one: '{count} plik', few: '{count} pliki', many: '{count} plików', other: '{count} pliku' }),
      'pl',
    )
    const items = (count: number) => polish.t('common.items', { count })
    expect([1, 3, 5, 22].map(items)).toEqual(['1 plik', '3 pliki', '5 plików', '22 pliki'])
    expect(createTranslator(en, 'de').t('common.items', { count: 1234 })).toBe('1.234 items')
  })

  it('uses "other" where a language has no text for its form', () => {
    expect(createTranslator(withItems({ other: '{count} plików' }), 'pl').t('common.items',{ count: 1 })).toBe(
      '1 plików',
    )
  })

  it('keeps values that are not text in their place', () => {
    const element = { type: 'b' }
    expect(parts('common.usedOf', { used: element, total: 5 })).toEqual(['', element, ' of ', '5', ' used'])
  })
})

describe('matchLocale', () => {
  it('prefers earlier languages and accepts regional variants', () => {
    expect(matchLocale(['fr', 'pl-PL', 'en'], ['en', 'pl'])).toBe('pl')
    expect(matchLocale(['pt'], ['en', 'pt-BR'])).toBe('pt-BR')
    expect(matchLocale(['pt-br'], ['pt-PT', 'pt-BR'])).toBe('pt-BR')
  })

  it('finds nothing among unknown or malformed tags', () => {
    expect(matchLocale(['fr', '', '__proto__'], ['en'])).toBeNull()
  })
})

describe('formatLanguage', () => {
  it('uses the region of the browser only for the language of the interface', () => {
    expect(formatLanguage('en', ['de-DE', 'en-GB'])).toBe('en-GB')
    expect(formatLanguage('en', ['de-DE'])).toBe('en')
  })

  it('skips tags that Intl does not accept', () => {
    expect(formatLanguage('en', ['en-US@posix', 'en-GB'])).toBe('en-GB')
    expect(formatLanguage('en', ['en-US@posix'])).toBe('en')
  })
})

const flatten = (messages: Messages) =>
  Object.entries(messages as Record<string, Namespace>).flatMap(([namespace, entries]) =>
    Object.entries(entries).map(([key, message]) => [`${namespace}.${key}`, message] as const),
  )

const forms = (message: Message): string[] => (typeof message === 'string' ? [message] : Object.values(message))

const placeholders = (text: string) => new Set(Array.from(text.matchAll(/\{(\w+)\}/g), (match) => match[1]))

describe.each(Object.entries(locales))('catalog %s', (tag, { load }) => {
  const english = new Map(flatten(en))

  it('has a valid language tag', () => {
    expect(Intl.getCanonicalLocales(tag)).toEqual([tag])
  })

  it('has the same messages as English', async () => {
    expect(flatten(await load()).map(([key]) => key).sort()).toEqual([...english.keys()].sort())
  })

  it('has text without broken placeholders in every message', async () => {
    const broken = flatten(await load()).filter(([, message]) =>
      forms(message).some((text) => !text.trim() || /[{}]/.test(text.replace(/\{\w+\}/g, ''))),
    )
    expect(broken).toEqual([])
  })

  // English leaves out "one" where the count is always larger or the text does not change.
  it.skipIf(tag === 'en')('has the forms that its plural rules need', async () => {
    const needed = new Intl.PluralRules(tag).resolvedOptions().pluralCategories
    const missing = flatten(await load()).filter(
      ([, message]) => typeof message !== 'string' && needed.some((form) => message[form] === undefined),
    )
    expect(missing).toEqual([])
  })

  it('uses the placeholders of the English message', async () => {
    for (const [key, message] of flatten(await load())) {
      const original = english.get(key) ?? ''
      const expected = placeholders(forms(original).join())
      // Singular forms may leave out the number.
      if (typeof original !== 'string') expected.add('count')
      const general = placeholders(typeof message === 'string' ? message : message.other)
      const used = placeholders(forms(message).join())
      expect([...used].filter((name) => !expected.has(name)), key).toEqual([])
      expect([...expected].filter((name) => name !== 'count' && !general.has(name)), key).toEqual([])
    }
  })
})
