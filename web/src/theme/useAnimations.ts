import { useLayoutEffect } from 'react'
import { useStoredFlag } from '@/hooks/useStoredFlag'

export const ANIMATIONS_STORAGE_KEY = 'pavilion-animations'

/** The theme stops all motion while the page carries the attribute, which theme-init.js sets at startup. */
export function useAnimations() {
  const [enabled, setEnabled] = useStoredFlag(ANIMATIONS_STORAGE_KEY, true)
  useLayoutEffect(() => {
    document.documentElement.toggleAttribute('data-no-animations', !enabled)
  }, [enabled])
  return { enabled, setEnabled }
}
