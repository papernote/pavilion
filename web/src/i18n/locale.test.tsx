import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { paths } from '@/app/paths'
import { renderApp, renderUi } from '@/test/utils'
import { formatBytes } from '@/utils/formatBytes'
import { formatDate } from '@/utils/formatDate'
import { LOCALE_STORAGE_KEY, setLocale, startLocale, t } from './index'
import { en } from './locales/en'
import { locales } from './registry'
import { Trans } from './Trans'
import type { Messages } from './translate'

const catalogs = {
  de: vi.fn<() => Promise<Messages>>(),
  pl: vi.fn<() => Promise<Messages>>(),
  ru: vi.fn<() => Promise<Messages>>(),
}

// Test languages, since the setup file loads the registry before any mock applies.
const shipped = { ...locales }
Object.assign(locales, {
  de: { name: 'Deutsch', load: catalogs.de },
  pl: { name: 'Polski', load: catalogs.pl },
  ru: { name: 'Русский', load: catalogs.ru },
})

const german: Messages = {
  ...en,
  common: {
    ...en.common,
    language: 'Sprache',
    settings: 'Einstellungen',
    trash: 'Papierkorb',
    unknown: 'Unbekannt',
    usedOf: 'Von {total} sind {used} belegt',
  },
}
const polish: Messages = { ...en, common: { ...en.common, settings: 'Ustawienia' } }
const russian: Messages = {
  ...en,
  common: {
    ...en.common,
    language: 'Язык',
    settings: 'Настройки',
    trash: 'Корзина',
    unknown: 'Неизвестно',
    usedOf: 'Занято {used} из {total}',
  },
}

const browserLanguages = (...languages: string[]) =>
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages)

beforeEach(() => {
  catalogs.de.mockReset().mockResolvedValue(german)
  catalogs.pl.mockReset().mockResolvedValue(polish)
  catalogs.ru.mockReset().mockResolvedValue(russian)
})

afterEach(async () => {
  await setLocale('en')
  localStorage.clear()
})

describe('startLocale', () => {
  it('uses the language of the browser without storing it', async () => {
    browserLanguages('fr-FR', 'de-AT', 'en')
    await startLocale()
    expect(t('common.settings')).toBe('Einstellungen')
    expect(document.documentElement.lang).toBe('de')
    expect(localStorage.getItem(LOCALE_STORAGE_KEY)).toBeNull()
  })

  it('prefers the stored choice', async () => {
    browserLanguages('de')
    localStorage.setItem(LOCALE_STORAGE_KEY, 'pl')
    await startLocale()
    expect(t('common.settings')).toBe('Ustawienia')
  })

  it.each(['xx', '__proto__', 'constructor', ''])('ignores the stored value "%s"', async (stored) => {
    browserLanguages('de')
    localStorage.setItem(LOCALE_STORAGE_KEY, stored)
    await startLocale()
    expect(document.documentElement.lang).toBe('de')
  })

  it('falls back to English for unknown languages', async () => {
    browserLanguages('fr')
    await startLocale()
    expect(document.documentElement.lang).toBe('en')
  })

  it('stays in English when the catalog cannot be loaded', async () => {
    browserLanguages('de')
    catalogs.de.mockRejectedValue(new Error('offline'))
    await startLocale()
    expect(t('common.settings')).toBe('Settings')
  })
})

describe('setLocale', () => {
  it('stores the choice', async () => {
    await setLocale('de')
    expect(localStorage.getItem(LOCALE_STORAGE_KEY)).toBe('de')
  })

  it('ignores languages that do not exist', async () => {
    await setLocale('constructor')
    expect(t('common.settings')).toBe('Settings')
    expect(localStorage.getItem(LOCALE_STORAGE_KEY)).toBeNull()
  })

  it('keeps the last choice when an earlier catalog arrives later', async () => {
    let finish: (messages: Messages) => void = () => undefined
    catalogs.de.mockReturnValue(new Promise((resolve) => (finish = resolve)))
    const slow = setLocale('de')
    await setLocale('pl')
    finish(german)
    await slow
    expect(t('common.settings')).toBe('Ustawienia')
    expect(localStorage.getItem(LOCALE_STORAGE_KEY)).toBe('pl')
  })
})

describe('formats', () => {
  it('follow the language', async () => {
    const day = new Date(2026, 0, 31).getTime()
    expect([formatBytes(1536), formatDate(day), formatDate(Number.NaN)]).toEqual(['1.5 KB', 'Jan 31, 2026', 'Unknown'])
    await setLocale('de')
    expect([formatBytes(1536), formatDate(day), formatDate(Number.NaN)]).toEqual(['1,5 KB', '31.01.2026', 'Unbekannt'])
  })
})

describe('interface', () => {
  it('lets a translation move elements within a sentence', async () => {
    const { container } = renderUi(<Trans id="common.usedOf" values={{ used: <b>1</b>, total: <i>2</i> }} />)
    expect(container).toContainHTML('<b>1</b> of <i>2</i> used')
    await setLocale('de')
    await waitFor(() => expect(container).toContainHTML('Von <i>2</i> sind <b>1</b> belegt'))
  })

  it('switches the open page in the settings', async () => {
    renderApp(paths.settings)
    await userEvent.click(await screen.findByRole('combobox', { name: 'Language' }))
    await userEvent.click(screen.getByRole('option', { name: 'Deutsch' }))
    expect(await screen.findByRole('heading', { name: 'Einstellungen' })).toBeVisible()
    expect(screen.getByRole('link', { name: 'Papierkorb' })).toBeVisible()
    expect(screen.getByRole('combobox', { name: 'Sprache' })).toHaveTextContent('Deutsch')
  })

  it('shows non-Latin text in a Cyrillic language', async () => {
    renderApp(paths.settings)
    await userEvent.click(await screen.findByRole('combobox', { name: 'Language' }))
    await userEvent.click(screen.getByRole('option', { name: 'Русский' }))
    expect(await screen.findByRole('heading', { name: 'Настройки' })).toBeVisible()
    expect(screen.getByRole('link', { name: 'Корзина' })).toBeVisible()
    expect(screen.getByRole('combobox', { name: 'Язык' })).toHaveTextContent('Русский')
  })

  it('offers the languages before sign-in', async () => {
    renderApp(paths.login, { status: 'unauthenticated' })
    await userEvent.click(await screen.findByRole('button', { name: 'Language' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Deutsch' }))
    expect(await screen.findByRole('button', { name: 'Sprache' })).toBeVisible()
  })

  it('says when a language cannot be loaded', async () => {
    catalogs.de.mockRejectedValue(new Error('offline'))
    renderApp(paths.login, { status: 'unauthenticated' })
    await userEvent.click(await screen.findByRole('button', { name: 'Language' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Deutsch' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The language could not be loaded.')
  })

  it('offers no choice while there is only one language', async () => {
    const added = Object.fromEntries(Object.entries(locales).filter(([tag]) => !(tag in shipped)))
    for (const tag of Object.keys(added)) Reflect.deleteProperty(locales, tag)
    try {
      renderApp(paths.settings)
      expect(await screen.findByRole('group', { name: 'Theme' })).toBeVisible()
      expect(screen.queryByRole('combobox', { name: 'Language' })).toBeNull()
    } finally {
      Object.assign(locales, added)
    }
  })
})
