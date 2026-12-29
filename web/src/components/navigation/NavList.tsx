import Box from '@mui/material/Box'
import List from '@mui/material/List'
import ListItem from '@mui/material/ListItem'
import ListItemButton from '@mui/material/ListItemButton'
import ListItemIcon from '@mui/material/ListItemIcon'
import ListItemText from '@mui/material/ListItemText'
import Tooltip from '@mui/material/Tooltip'
import { Link, useLocation } from 'react-router'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { iconSize } from '@/theme/tokens'
import { fadingLabel } from './fadingLabel'
import { isActive, primaryNavItems } from './navItems'

export function NavList({ collapsed }: { collapsed: boolean }) {
  const t = useT()
  const { pathname } = useLocation()
  return (
    <Box
      component="nav"
      aria-label={t('app.mainNavigation')}
      sx={{ flex: 1, minHeight: 0, overflowX: 'hidden', overflowY: 'auto', scrollbarWidth: 'thin', p: 1.5 }}
    >
      <List disablePadding sx={{ display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gap: 0.5 }}>
        {primaryNavItems.map((item) => {
          const active = isActive(item, pathname)
          const label = t(item.label)
          return (
            <ListItem key={item.to} disablePadding>
              <Tooltip title={collapsed ? label : ''} placement="right">
                <ListItemButton
                  component={Link}
                  to={item.to}
                  selected={active}
                  aria-current={active ? 'page' : undefined}
                  aria-label={collapsed ? label : undefined}
                  sx={{ minHeight: 40, px: '13px', py: 0.5, overflow: 'hidden' }}
                >
                  <ListItemIcon sx={{ minWidth: 36, color: active ? 'primary.main' : 'text.secondary', ...motion.colors }}>
                    <item.icon sx={{ fontSize: iconSize.medium }} />
                  </ListItemIcon>
                  <ListItemText
                    primary={label}
                    slotProps={{ primary: { variant: 'body2', sx: fadingLabel(collapsed) } }}
                  />
                </ListItemButton>
              </Tooltip>
            </ListItem>
          )
        })}
      </List>
    </Box>
  )
}
