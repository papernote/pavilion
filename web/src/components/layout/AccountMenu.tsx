import SignOutIcon from '@mui/icons-material/Logout'
import ButtonBase from '@mui/material/ButtonBase'
import Tooltip from '@mui/material/Tooltip'
import { useId, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useCurrentUser } from '@/app/session'
import { ActionMenu } from '@/components/common/ActionMenu'
import { UserAvatar } from '@/components/common/UserAvatar'
import { accountSheetNavItems, isActive, secondaryNavItems } from '@/components/navigation/navItems'
import { StorageMeter } from '@/components/navigation/StorageMeter'
import { useConfirmedSignOut } from '@/features/auth/useConfirmedSignOut'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { iconSize, layout } from '@/theme/tokens'
import { cleanText } from '@/utils/foreignText'

/** The avatar, with settings, administration and sign-out in its menu, plus storage and trash on mobile. */
export function AccountMenu() {
  const t = useT()
  const isMobile = useIsMobile()
  const { username, role } = useCurrentUser()
  const { requestSignOut, dialog } = useConfirmedSignOut()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null)
  const menuId = useId()
  const open = anchorEl !== null
  const name = cleanText(username)
  const pages = [...(isMobile ? accountSheetNavItems : []), ...secondaryNavItems(role)]
  const isMarked = open || pages.some((item) => isActive(item, pathname))
  return (
    <>
      <Tooltip title={name} placement="right">
        <ButtonBase
          aria-label={t('app.accountOf', { name })}
          aria-haspopup="menu"
          aria-expanded={open}
          aria-controls={open ? menuId : undefined}
          onClick={(event) => setAnchorEl(event.currentTarget)}
          sx={{
            flexShrink: 0,
            width: { xs: layout.touchTarget, md: 40 },
            height: { xs: layout.touchTarget, md: 40 },
            borderRadius: '50%',
            bgcolor: isMarked ? 'action.selected' : 'transparent',
            ...motion.colors,
            '&:hover': { bgcolor: isMarked ? 'action.selected' : 'action.hover' },
            '&.Mui-focusVisible': { outlineOffset: -2 },
          }}
        >
          <UserAvatar name={username} size={32} />
        </ButtonBase>
      </Tooltip>
      <ActionMenu
        id={menuId}
        open={open}
        onClose={() => setAnchorEl(null)}
        title={name}
        anchorEl={anchorEl}
        above
        sheetHeader={<StorageMeter />}
        actions={[
          ...pages.map((item) => ({
            id: item.to,
            label: t(item.label),
            icon: <item.icon sx={{ fontSize: iconSize.medium }} />,
            onSelect: () => void navigate(item.to),
          })),
          {
            id: 'sign-out',
            label: t('common.signOut'),
            icon: <SignOutIcon sx={{ fontSize: iconSize.medium }} />,
            dividerBefore: true,
            onSelect: requestSignOut,
          },
        ]}
      />
      {dialog}
    </>
  )
}
