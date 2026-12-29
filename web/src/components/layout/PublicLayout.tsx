import Box from '@mui/material/Box'
import type { ReactNode } from 'react'
import { LanguageMenuButton } from '@/components/common/LanguageSelect'
import { Logo } from '@/components/common/Logo'
import { ThemeMenuButton } from '@/components/common/ThemeSelect'
import { layout, safeArea } from '@/theme/tokens'

/** Used by public share pages, which never read the session. */
export function PublicLayout({ children }: { children: ReactNode }) {
  return (
    <Box sx={{ minHeight: '100dvh', display: 'flex', flexDirection: 'column' }}>
      <Box
        component="header"
        sx={{
          minHeight: {
            xs: `calc(${layout.mobileTopBarHeight}px + ${safeArea.top})`,
            md: `calc(${layout.topBarHeight}px + ${safeArea.top})`,
          },
          pt: safeArea.top,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          pl: { xs: `max(16px, ${safeArea.left})`, md: `max(24px, ${safeArea.left})` },
          pr: { xs: `max(6px, ${safeArea.right})`, md: `max(16px, ${safeArea.right})` },
          bgcolor: 'background.paper',
        }}
      >
        <Logo />
        <Box sx={{ display: 'flex' }}>
          <LanguageMenuButton />
          <ThemeMenuButton />
        </Box>
      </Box>
      <Box sx={{ flex: 1, pr: safeArea.right, pb: safeArea.bottom, pl: safeArea.left }}>
        <Box component="main" sx={{ width: '100%', maxWidth: 960, mx: 'auto', p: { xs: 2, md: 4 } }}>
          {children}
        </Box>
      </Box>
    </Box>
  )
}
