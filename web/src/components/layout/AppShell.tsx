import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import { type ReactNode, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation } from 'react-router'
import { schedulePagePreload } from '@/app/pages'
import { BottomNav, NavigationDrawer } from '@/components/navigation/MobileNavigation'
import { Sidebar } from '@/components/navigation/Sidebar'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useStoredFlag } from '@/hooks/useStoredFlag'
import { useT } from '@/i18n'
import { layout, safeArea } from '@/theme/tokens'
import { ShellSlotsContext } from './shellSlots'
import { TopBar } from './TopBar'

export function AppShell({ children }: { children: ReactNode }) {
  const t = useT()
  const isMobile = useIsMobile()
  const { pathname } = useLocation()
  const [collapsed, setCollapsed] = useStoredFlag('pavilion-sidebar-collapsed')
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [topBar, setTopBar] = useState<HTMLElement | null>(null)
  const [panel, setPanel] = useState<HTMLElement | null>(null)
  const slots = useMemo(() => ({ topBar, panel }), [topBar, panel])
  const mainRef = useRef<HTMLElement>(null)
  const previousPath = useRef(pathname)

  useEffect(schedulePagePreload, [])

  useEffect(() => {
    if (previousPath.current === pathname) return
    previousPath.current = pathname
    const main = mainRef.current
    if (!main) return
    main.scrollTop = 0
    main.focus({ preventScroll: true })
  }, [pathname])

  return (
    <ShellSlotsContext value={slots}>
      <Button
        variant="contained"
        onClick={() => mainRef.current?.focus()}
        sx={{
          position: 'fixed',
          top: `calc(8px + ${safeArea.top})`,
          left: `calc(8px + ${safeArea.left})`,
          zIndex: 'tooltip',
          '&:not(:focus)': { transform: 'translateY(-400%)' },
        }}
      >
        {t('app.skipToContent')}
      </Button>
      <Box sx={{ display: 'flex', height: '100dvh' }}>
        {!isMobile && <Sidebar collapsed={collapsed} onToggle={() => setCollapsed(!collapsed)} />}
        <Box sx={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column' }}>
          <TopBar onMenuClick={isMobile ? () => setDrawerOpen(true) : undefined} menuExpanded={drawerOpen} slotRef={setTopBar} />
          <Box
            sx={{ flex: 1, minHeight: 0, display: 'flex', pl: { xs: safeArea.left, md: 0 }, pr: safeArea.right }}
          >
            <Box
              component="main"
              ref={mainRef}
              tabIndex={-1}
              sx={{ flex: 1, minWidth: 0, overflowY: 'auto', scrollbarGutter: 'stable', outline: 'none' }}
            >
              <Box sx={{ maxWidth: layout.contentMaxWidth, mx: 'auto', p: { xs: 2, md: 4 } }}>{children}</Box>
            </Box>
            <Box ref={setPanel} sx={{ flexShrink: 0, overflow: 'hidden' }} />
          </Box>
          {isMobile && <BottomNav />}
        </Box>
      </Box>
      {isMobile && <NavigationDrawer open={drawerOpen} onClose={() => setDrawerOpen(false)} />}
    </ShellSlotsContext>
  )
}
