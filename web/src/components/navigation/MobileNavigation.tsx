import CloseIcon from '@mui/icons-material/Close'
import BottomNavigation from '@mui/material/BottomNavigation'
import BottomNavigationAction from '@mui/material/BottomNavigationAction'
import Box from '@mui/material/Box'
import Drawer from '@mui/material/Drawer'
import IconButton from '@mui/material/IconButton'
import { Link, useLocation } from 'react-router'
import { Logo } from '@/components/common/Logo'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { iconSize, layout, safeArea } from '@/theme/tokens'
import { NavList } from './NavList'
import { bottomNavItems, isActive } from './navItems'

export function NavigationDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const t = useT()
  return (
    <Drawer
      open={open}
      onClose={onClose}
      slotProps={{
        paper: {
          role: 'dialog',
          'aria-modal': true,
          'aria-label': t('app.navigation'),
          sx: {
            width: `calc(280px + ${safeArea.left})`,
            maxWidth: '85vw',
            pt: safeArea.top,
            pb: safeArea.bottom,
            pl: safeArea.left,
          },
        },
      }}
    >
      <Box
        sx={{
          height: layout.mobileTopBarHeight,
          flexShrink: 0,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          pl: 3,
          pr: 1,
        }}
      >
        <Logo />
        <IconButton aria-label={t('app.closeNavigation')} onClick={onClose}>
          <CloseIcon />
        </IconButton>
      </Box>
      <NavList onNavigate={onClose} showSecondary />
    </Drawer>
  )
}

export function BottomNav() {
  const t = useT()
  const { pathname } = useLocation()
  const active = bottomNavItems.find((item) => isActive(item, pathname))
  return (
    <BottomNavigation
      component="nav"
      aria-label={t('app.sections')}
      showLabels
      value={active?.to ?? false}
      sx={{
        flexShrink: 0,
        height: 'auto',
        minHeight: layout.bottomNavHeight,
        pb: safeArea.bottom,
        pl: safeArea.left,
        pr: safeArea.right,
        borderTop: 1,
        borderColor: 'divider',
      }}
    >
      {bottomNavItems.map((item) => (
        <BottomNavigationAction
          key={item.to}
          component={Link}
          to={item.to}
          value={item.to}
          label={t(item.shortLabel ?? item.label)}
          icon={<item.icon sx={{ fontSize: iconSize.medium }} />}
          aria-current={item === active ? 'page' : undefined}
          sx={{
            minWidth: 0,
            px: 0.5,
            '& .MuiBottomNavigationAction-label, & .MuiBottomNavigationAction-label.Mui-selected': {
              fontSize: '0.75rem',
              mt: 0.25,
            },
            '&.Mui-selected svg': motion.pop,
            '&.Mui-focusVisible': { outlineOffset: -2 },
          }}
        />
      ))}
    </BottomNavigation>
  )
}
