import { describe, expect, it } from 'vitest'
import { defaultExpiry, expiresSoon, expiryOptions, expiryProblem, expiryTime, hasExpired } from './expiry'

const now = new Date('2026-05-10T12:00:00').getTime()
const day = 86_400_000

describe('expiry', () => {
  it('counts days from now and treats never as no expiry', () => {
    expect(expiryTime({ choice: '7', date: '' }, now)).toBe(now + 7 * day)
    expect(expiryTime({ choice: 'never', date: '' }, now)).toBeNull()
  })

  it('never offers more than the server allows', () => {
    expect(expiryOptions(30).map(({ value }) => value)).toEqual(['1', '7', '30', 'date'])
    expect(expiryOptions().at(-1)?.value).toBe('never')
    expect(defaultExpiry(7, 3).choice).toBe('3')
  })

  it('checks a chosen date', () => {
    expect(expiryProblem({ choice: 'date', date: '' }, 0, now)).toBe('Choose a date.')
    expect(expiryProblem({ choice: 'date', date: '2026-05-09' }, 0, now)).toBe('Choose a date in the future.')
    expect(expiryProblem({ choice: 'date', date: '2026-05-20' }, 7, now)).toBe('This server allows at most 7 days.')
    expect(expiryProblem({ choice: 'date', date: '2026-05-12' }, 7, now)).toBeNull()
  })

  it('knows when something has expired', () => {
    expect(hasExpired(now, now)).toBe(true)
    expect(hasExpired(now + 1, now)).toBe(false)
    expect(hasExpired(null, now)).toBe(false)
  })

  it('knows when something expires soon', () => {
    expect(expiresSoon(now + 3 * day, now)).toBe(true)
    expect(expiresSoon(now + 4 * day, now)).toBe(false)
    expect(expiresSoon(now, now)).toBe(false)
    expect(expiresSoon(null, now)).toBe(false)
  })
})
