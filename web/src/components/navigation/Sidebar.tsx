import Box from '@mui/material/Box'
import { Link } from 'react-router'
import { paths } from '@/app/paths'
import { Logo } from '@/components/common/Logo'
import { useT } from '@/i18n'
import { layout, safeArea } from '@/theme/tokens'
import { NavList } from './NavList'
import { SidebarFooter } from './SidebarFooter'

interface SidebarProps {
  collapsed: boolean
  onToggle: () => void
}

/** Logo, icons and avatar share one vertical axis in both states; only the width and the labels change. */
export function Sidebar({ collapsed, onToggle }: SidebarProps) {
  const t = useT()
  return (
    <Box
      sx={{
        width: `calc(${collapsed ? layout.sidebarCollapsedWidth : layout.sidebarWidth}px + ${safeArea.left})`,
        transition: 'width 200ms ease',
        overflow: 'hidden',
        pt: safeArea.top,
        pb: safeArea.bottom,
        pl: safeArea.left,
        flexShrink: 0,
        display: 'flex',
        flexDirection: 'column',
        bgcolor: 'background.paper',
      }}
    >
      <Box
        component={Link}
        to={paths.files}
        aria-label={t('app.home')}
        sx={{
          height: layout.topBarHeight,
          flexShrink: 0,
          display: 'flex',
          alignItems: 'center',
          px: '14px',
          color: 'text.primary',
          textDecoration: 'none',
        }}
      >
        <Logo collapsed={collapsed} />
      </Box>
      <NavList collapsed={collapsed} />
      <Box sx={{ flexShrink: 0, p: 1.5 }}>
        <SidebarFooter collapsed={collapsed} onToggle={onToggle} />
      </Box>
    </Box>
  )
}
