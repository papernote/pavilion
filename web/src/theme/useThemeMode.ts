import { useColorScheme } from '@mui/material/styles'

export const THEME_STORAGE_KEY = 'pavilion-theme'

export type ThemeMode = 'light' | 'dark' | 'system'

export function useThemeMode() {
  const { mode = 'system', systemMode, setMode } = useColorScheme()
  const resolved = mode === 'system' ? (systemMode ?? 'light') : mode
  return { mode, resolved, setMode: setMode as (mode: ThemeMode) => void }
}
