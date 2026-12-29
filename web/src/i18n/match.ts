const base = (tag: string) => tag.toLowerCase().split('-')[0]

/** The first preferred language that is available, exactly or in another regional variant. */
export function matchLocale(preferred: readonly string[], available: readonly string[]): string | null {
  for (const tag of preferred) {
    const match =
      available.find((locale) => locale.toLowerCase() === tag.toLowerCase()) ??
      available.find((locale) => base(locale) === base(tag))
    if (match) return match
  }
  return null
}

/** Some systems report tags such as en-US@posix, which make every Intl formatter throw. */
function isValidTag(tag: string): boolean {
  try {
    return Intl.getCanonicalLocales(tag).length > 0
  } catch {
    return false
  }
}

/** Keeps regional formats: an English interface shows British dates to a browser set to en-GB. */
export function formatLanguage(locale: string, preferred: readonly string[]): string {
  return preferred.find((tag) => base(tag) === base(locale) && isValidTag(tag)) ?? locale
}
