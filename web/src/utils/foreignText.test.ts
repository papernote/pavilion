import { describe, expect, it } from 'vitest'
import { cleanText } from './foreignText'

describe('cleanText', () => {
  it('removes control, direction and invisible characters', () => {
    expect(cleanText('Phone\u202E\u2066 of\n\u0000Ada\u200F ')).toBe('Phone of Ada')
    expect(cleanText('a\u00ADb\u3164c\u{E0041}d\u200De\u200Bf\uFE0Fg')).toBe('abcdefg')
  })

  it.each(['', ' ', '\u3164', '\u200B\u202E', '\u2800', '\u115F\u1160'])('names what shows nothing (%j)', (text) => {
    expect(cleanText(text)).toBe('(unnamed)')
  })

  it.each([
    '👩‍💻 👩🏽‍🚀 ❤️‍🔥 1️⃣ 🇵🇱',
    'مرحبا',
    'می‌خواهم',
    'क्‍ष श्री',
    'ශ්‍රී ලංකා',
    'Žółć 漢字 한국어',
  ])('keeps %s', (text) => {
    expect(cleanText(text)).toBe(text)
  })

  it('limits the length in characters', () => {
    expect(Array.from(cleanText('😀'.repeat(100)))).toHaveLength(64)
    expect(cleanText('a'.repeat(64))).toBe('a'.repeat(64))
  })
})
