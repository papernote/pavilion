import BottomNavigation from '@mui/material/BottomNavigation'
import BottomNavigationAction from '@mui/material/BottomNavigationAction'
import { Link, useLocation } from 'react-router'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { iconSize, layout, safeArea } from '@/theme/tokens'
import { bottomNavItems, isActive } from './navItems'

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
          aria-label={t(item.label)}
          icon={<item.icon sx={{ fontSize: iconSize.medium }} />}
          aria-current={item === active ? 'page' : undefined}
          sx={{
            minWidth: 0,
            px: 0.5,
            '&.Mui-selected svg': motion.pop,
            '&.Mui-focusVisible': { outlineOffset: -2 },
          }}
        />
      ))}
    </BottomNavigation>
  )
}
