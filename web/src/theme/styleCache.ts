import createCache, { type EmotionCache } from '@emotion/cache'

interface SheetOptions {
  key: string
  container: Node
}

// Emotion's default sheet creates <style> elements, which the CSP blocks; constructed sheets are allowed.
class ConstructedStyleSheet {
  private static scoped: CSSStyleSheet | undefined

  readonly key: string
  readonly container: Node
  readonly isSpeedy = true
  tags: CSSStyleSheet[] = []
  before: unknown = null

  constructor(options: SheetOptions) {
    this.key = options.key
    this.container = options.container
  }

  insert(rule: string) {
    const sheet = this.tags[0] ?? this.adopt()
    try {
      sheet.insertRule(rule, sheet.cssRules.length)
    } catch {
      // Selectors for other browsers' vendor prefixes are invalid here and can be skipped.
    }
  }

  flush() {
    document.adoptedStyleSheets = document.adoptedStyleSheets.filter((sheet) => !this.tags.includes(sheet))
    this.tags = []
  }

  hydrate() {}

  private adopt() {
    const sheet = new CSSStyleSheet()
    this.tags = [sheet]
    const { scoped } = ConstructedStyleSheet
    if (this.key.endsWith('-global') && scoped) {
      // Global rules must stay before component rules so components can override them.
      const sheets = [...document.adoptedStyleSheets]
      sheets.splice(sheets.indexOf(scoped), 0, sheet)
      document.adoptedStyleSheets = sheets
    } else {
      document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet]
      if (!this.key.endsWith('-global')) ConstructedStyleSheet.scoped = sheet
    }
    return sheet
  }
}

export function createStyleCache(): EmotionCache {
  const cache = createCache({ key: 'pv' })
  if ('adoptedStyleSheets' in document) {
    cache.sheet = new ConstructedStyleSheet({
      key: cache.key,
      container: document.head,
    }) as unknown as EmotionCache['sheet']
  }
  return cache
}
