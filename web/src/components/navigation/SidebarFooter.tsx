import SignOutIcon from '@mui/icons-material/Logout'
import Box from '@mui/material/Box'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import Typography from '@mui/material/Typography'
import { Link, useLocation } from 'react-router'
import { useCurrentUser } from '@/app/session'
import { UserAvatar } from '@/components/common/UserAvatar'
import { AccountMenu } from '@/components/layout/AccountMenu'
import { useConfirmedSignOut } from '@/features/auth/useConfirmedSignOut'
import { useT } from '@/i18n'
import { selectedTint } from '@/theme/tint'
import { iconSize, layout } from '@/theme/tokens'
import { cleanText } from '@/utils/foreignText'
import { CollapseButton, type CollapseButtonProps } from './CollapseButton'
import { isActive, secondaryNavItems } from './navItems'
import { StorageMeter } from './StorageMeter'
import { StorageUsage } from './StorageUsage'

// The content keeps its width while the sidebar closes over it.
const OPEN_WIDTH = layout.sidebarWidth - 24

function CollapsedFooter({ onToggle }: Pick<CollapseButtonProps, 'onToggle'>) {
  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 1.5 }}>
      <CollapseButton collapsed onToggle={onToggle} />
      <Box sx={{ width: '100%' }}>
        <StorageUsage collapsed />
      </Box>
      <AccountMenu />
    </Box>
  )
}

const tool = { color: 'text.secondary', '&:hover': { color: 'text.primary', bgcolor: 'action.hover' } }
const activeTool = { color: 'primary.main', bgcolor: selectedTint, '&:hover': { bgcolor: selectedTint } }

function OpenFooter({ onToggle }: Pick<CollapseButtonProps, 'onToggle'>) {
  const t = useT()
  const { username, role } = useCurrentUser()
  const { pathname } = useLocation()
  const { requestSignOut, dialog } = useConfirmedSignOut()
  const buttons = (
    <>
      {secondaryNavItems(role).map((item) => {
        const active = isActive(item, pathname)
        return (
          <Tooltip key={item.to} title={t(item.label)} placement="top">
            <IconButton
              component={Link}
              to={item.to}
              aria-label={t(item.label)}
              aria-current={active ? 'page' : undefined}
              sx={active ? activeTool : tool}
            >
              <item.icon sx={{ fontSize: iconSize.medium }} />
            </IconButton>
          </Tooltip>
        )
      })}
      <Tooltip title={t('common.signOut')} placement="top">
        <IconButton aria-label={t('common.signOut')} onClick={requestSignOut} sx={tool}>
          <SignOutIcon sx={{ fontSize: iconSize.medium }} />
        </IconButton>
      </Tooltip>
      <CollapseButton collapsed={false} onToggle={onToggle} />
      {dialog}
    </>
  )
  return (
    <Box sx={{ width: OPEN_WIDTH, display: 'flex', flexDirection: 'column', gap: 1.5 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.25, px: '10px' }}>
        <UserAvatar name={username} />
        <Box sx={{ minWidth: 0 }}>
          <Typography variant="body2" noWrap sx={{ fontWeight: 550, lineHeight: 1.3 }}>
            {cleanText(username)}
          </Typography>
          <Typography variant="caption" component="p" noWrap sx={{ color: 'text.secondary', lineHeight: 1.3 }}>
            {t(role === 'admin' ? 'settings.roleAdmin' : 'settings.roleUser')}
          </Typography>
        </Box>
      </Box>
      <Box sx={{ px: '13px' }}>
        <StorageMeter />
      </Box>
      <Box sx={{ display: 'flex', justifyContent: 'space-between', px: '5px' }}>{buttons}</Box>
    </Box>
  )
}

/** Account, storage and one row of buttons; collapsed, the buttons move into the menu of the account. */
export const SidebarFooter = ({ collapsed, onToggle }: CollapseButtonProps) =>
  collapsed ? <CollapsedFooter onToggle={onToggle} /> : <OpenFooter onToggle={onToggle} />
