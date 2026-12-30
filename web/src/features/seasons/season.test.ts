import { describe, expect, it } from 'vitest'
import { seasonOn } from './season'

const on = (year: number, month: number, day: number) => seasonOn(new Date(year, month - 1, day))

describe('seasonOn', () => {
  it('knows the fixed days', () => {
    expect(on(2026, 12, 31)).toBe('newYear')
    expect(on(2027, 1, 1)).toBe('newYear')
    expect(on(2027, 3, 20)).toBe('spring')
    expect(on(2027, 6, 21)).toBe('summer')
    expect(on(2027, 9, 22)).toBe('autumn')
    expect(on(2027, 12, 21)).toBe('winter')
  })

  it('follows the lunar calendar for Chinese New Year', () => {
    expect(on(2027, 2, 6)).toBe('lunarNewYear')
    expect(on(2028, 1, 26)).toBe('lunarNewYear')
    expect(on(2027, 2, 7)).toBeNull()
  })

  it('shows nothing on an ordinary day', () => {
    expect(on(2027, 5, 4)).toBeNull()
  })
})
