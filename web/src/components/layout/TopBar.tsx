import Box from '@mui/material/Box'
import { type ReactNode, type Ref } from 'react'
import { createPortal } from 'react-dom'
import { useIsMobile } from '@/hooks/useIsMobile'
import { layout, safeArea } from '@/theme/tokens'
import { AccountMenu } from './AccountMenu'
import { useShellSlots } from './shellSlots'

export function TopBar({ slotRef }: { slotRef: Ref<HTMLDivElement> }) {
  const isMobile = useIsMobile()
  return (
    <Box
      component="header"
      sx={{
        height: {
          xs: `calc(${layout.mobileTopBarHeight}px + ${safeArea.top})`,
          md: `calc(${layout.topBarHeight}px + ${safeArea.top})`,
        },
        pt: safeArea.top,
        pl: { xs: `calc(16px + ${safeArea.left})`, md: 4 },
        pr: { xs: `max(6px, ${safeArea.right})`, md: `max(16px, ${safeArea.right})` },
        flexShrink: 0,
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 1,
        bgcolor: { xs: 'background.paper', md: 'transparent' },
        // Pages without a search have nothing to show here.
        ...(!isMobile && { '&:has(> [data-slot]:empty)': { display: 'none' } }),
      }}
    >
      <Box ref={slotRef} data-slot sx={{ flex: 1, minWidth: 0, maxWidth: 560 }} />
      {isMobile && <AccountMenu />}
    </Box>
  )
}

/** Renders page controls, such as the search field, inside the top bar. */
export function TopBarContent({ children }: { children: ReactNode }) {
  const { topBar } = useShellSlots()
  return topBar && createPortal(children, topBar)
}
