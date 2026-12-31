import { afterEach, describe, expect, it, vi } from 'vitest'

describe.each(['native', 'fallback'])('fromBase64Url with the %s decoder', (decoder) => {
  const load = async () => {
    vi.resetModules()
    if (decoder === 'fallback') vi.stubGlobal('Uint8Array', class extends Uint8Array { static fromBase64 = undefined })
    return import('./bytes')
  }

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('reads every length', async () => {
    const { fromBase64Url, toBase64Url } = await load()
    for (let length = 0; length < 70; length++) {
      const bytes = Array.from({ length }, (_, index) => (index * 37 + 251) % 256)
      expect(Array.from(fromBase64Url(toBase64Url(Uint8Array.from(bytes))))).toEqual(bytes)
    }
  })

  it.each(['A', 'AB', 'AAB', 'AA==', 'AA A', 'AAA\n', '+/+/'])('refuses %j', async (text) => {
    const { fromBase64Url } = await load()
    expect(() => fromBase64Url(text)).toThrow(expect.objectContaining({ name: 'FormatError' }))
  })
})
