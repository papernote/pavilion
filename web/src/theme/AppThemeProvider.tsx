import { CacheProvider } from '@emotion/react'
import CssBaseline from '@mui/material/CssBaseline'
import { ThemeProvider } from '@mui/material/styles'
import { type ReactNode, useEffect } from 'react'
import { createStyleCache } from './styleCache'
import { theme } from './theme'
import { darkColors, lightColors } from './tokens'
import { THEME_STORAGE_KEY, useThemeMode } from './useThemeMode'

const styleCache = createStyleCache()

function BrowserThemeColor() {
  const { resolved } = useThemeMode()
  useEffect(() => {
    const color = resolved === 'dark' ? darkColors.background : lightColors.background
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', color)
  }, [resolved])
  return null
}

export function AppThemeProvider({ children }: { children: ReactNode }) {
  return (
    <CacheProvider value={styleCache}>
      <ThemeProvider theme={theme} defaultMode="system" modeStorageKey={THEME_STORAGE_KEY} noSsr>
        <CssBaseline enableColorScheme />
        <BrowserThemeColor />
        {children}
      </ThemeProvider>
    </CacheProvider>
  )
}
