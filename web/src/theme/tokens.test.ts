import { describe, expect, it } from 'vitest'
import { avatarColors, darkColors, lightColors } from './tokens'

function luminance(hex: string) {
  const channels = [1, 3, 5].map((start) => {
    const value = parseInt(hex.slice(start, start + 2), 16) / 255
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
  }) as [number, number, number]
  return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]
}

function contrast(a: string, b: string) {
  const [low, high] = [luminance(a), luminance(b)].sort((x, y) => x - y) as [number, number]
  return (high + 0.05) / (low + 0.05)
}

describe.each([
  ['light', lightColors],
  ['dark', darkColors],
] as const)('%s palette', (scheme, colors) => {
  const surfaces = [colors.background, colors.surface, colors.elevated]

  it.each(['text', 'textMuted', 'primary', 'danger'] as const)('%s is AA text on every surface', (key) => {
    for (const surface of surfaces) expect(contrast(colors[key], surface)).toBeGreaterThanOrEqual(4.5)
  })

  it('has AA text on filled controls', () => {
    expect(contrast(colors.onPrimary, colors.primary)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(colors.onPrimary, colors.primaryHover)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(colors.onSecondary, colors.secondary)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(colors.onDanger, colors.danger)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(colors.onDanger, colors.dangerHover)).toBeGreaterThanOrEqual(4.5)
  })

  it('has visible avatars', () => {
    for (const color of avatarColors[scheme]) {
      for (const surface of surfaces) expect(contrast(color, surface)).toBeGreaterThanOrEqual(3)
    }
  })

  it('has visible control borders', () => {
    for (const surface of surfaces) expect(contrast(colors.controlBorder, surface)).toBeGreaterThanOrEqual(3)
  })
})
