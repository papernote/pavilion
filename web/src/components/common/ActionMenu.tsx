import MoreIcon from '@mui/icons-material/MoreHoriz'
import Box from '@mui/material/Box'
import Divider from '@mui/material/Divider'
import IconButton from '@mui/material/IconButton'
import ListItemIcon from '@mui/material/ListItemIcon'
import ListItemText from '@mui/material/ListItemText'
import Menu from '@mui/material/Menu'
import MenuItem from '@mui/material/MenuItem'
import MenuList from '@mui/material/MenuList'
import Tooltip from '@mui/material/Tooltip'
import { type ReactNode, useId, useState } from 'react'
import { useIsMobile } from '@/hooks/useIsMobile'
import { BottomSheet } from './BottomSheet'

const MIN_WIDTH = 208

const roomyList = {
  p: '6px',
  '& .MuiMenuItem-root': { minHeight: 40, px: 1, borderRadius: '6px' },
  '& .MuiDivider-root': { my: '6px', mx: '-6px' },
}

export interface Action {
  id: string
  label: string
  icon?: ReactNode
  onSelect: () => void
  disabled?: boolean
  destructive?: boolean
  selected?: boolean
  dividerBefore?: boolean
}

export interface ActionMenuProps {
  open: boolean
  onClose: () => void
  /** Names the menu, and is shown as the sheet heading on mobile. */
  title: string
  actions: Action[]
  anchorEl?: HTMLElement | null
  /** Use instead of anchorEl for context menus. */
  anchorPosition?: { top: number; left: number }
  /** A roomier menu that floats above its trigger. */
  above?: boolean
  /** Shown between the heading and the actions of the mobile sheet. */
  sheetHeader?: ReactNode
  id?: string
}

export function ActionMenu({ open, onClose, title, actions, anchorEl, anchorPosition, above = false, sheetHeader, id }: ActionMenuProps) {
  const isMobile = useIsMobile()
  const items = actions.flatMap((action) => [
    action.dividerBefore && <Divider key={`${action.id}-divider`} component="li" />,
    <MenuItem
      key={action.id}
      disabled={action.disabled}
      selected={action.selected}
      onClick={() => {
        onClose()
        action.onSelect()
      }}
      sx={action.destructive ? { color: 'error.main' } : undefined}
    >
      {action.icon && <ListItemIcon sx={{ color: 'inherit' }}>{action.icon}</ListItemIcon>}
      <ListItemText disableTypography>{action.label}</ListItemText>
    </MenuItem>,
  ])

  if (isMobile) {
    return (
      <BottomSheet open={open} onClose={onClose} title={title}>
        {sheetHeader && <Box sx={{ px: 2.5, pb: 1.5, flexShrink: 0 }}>{sheetHeader}</Box>}
        <MenuList id={id} aria-label={title} autoFocusItem={open} sx={{ overflowY: 'auto', py: 0 }}>
          {items}
        </MenuList>
      </BottomSheet>
    )
  }

  return (
    <Menu
      open={open}
      onClose={onClose}
      anchorEl={anchorEl}
      anchorReference={anchorPosition ? 'anchorPosition' : 'anchorEl'}
      anchorPosition={anchorPosition}
      {...(above && {
        anchorOrigin: { vertical: 'top', horizontal: 'left' },
        transformOrigin: { vertical: 'bottom', horizontal: 'left' },
        marginThreshold: 8,
      })}
      slotProps={{
        list: { id, 'aria-label': title, ...(above && { sx: roomyList }) },
        ...(above && { paper: { sx: { mt: -1, minWidth: MIN_WIDTH } } }),
      }}
    >
      {items}
    </Menu>
  )
}

export interface ActionMenuButtonProps {
  /** Accessible name of the trigger, for example "Actions for report.pdf". */
  label: string
  title?: string
  actions: Action[]
  icon?: ReactNode
}

export function ActionMenuButton({ label, title = label, actions, icon }: ActionMenuButtonProps) {
  const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null)
  const menuId = useId()
  const open = anchorEl !== null
  return (
    <>
      <Tooltip title={icon ? label : ''}>
        <IconButton
          aria-label={label}
          aria-haspopup="menu"
          aria-expanded={open}
          aria-controls={open ? menuId : undefined}
          onClick={(event) => setAnchorEl(event.currentTarget)}
          sx={icon ? undefined : { '&:hover': { bgcolor: 'transparent' } }}
        >
          {icon ?? <MoreIcon />}
        </IconButton>
      </Tooltip>
      <ActionMenu
        id={menuId}
        open={open}
        onClose={() => setAnchorEl(null)}
        title={title}
        actions={actions}
        anchorEl={anchorEl}
      />
    </>
  )
}
