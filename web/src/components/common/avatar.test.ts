import { describe, expect, it } from 'vitest'
import { avatarColors } from '@/theme/tokens'
import { avatarOf, sceneNames } from './avatar'

const names = Array.from({ length: 500 }, (_, index) => `user${index}`)

describe('avatarOf', () => {
  it('always gives a name the same avatar', () => {
    for (const name of ['ada', 'bob', '', 'Zoë']) expect(avatarOf(name)).toEqual(avatarOf(name))
  })

  it('uses every scene in every color', () => {
    const seen = new Set(names.map((name) => `${avatarOf(name).scene} ${avatarOf(name).color}`))
    expect(seen.size).toBe(sceneNames.length * avatarColors.light.length)
  })

  it('rarely gives two names the same avatar', () => {
    const seen = new Set(names.map((name) => JSON.stringify(avatarOf(name))))
    expect(seen.size).toBeGreaterThan(names.length * 0.95)
  })
})
