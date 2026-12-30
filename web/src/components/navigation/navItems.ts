import AdminIcon from '@mui/icons-material/AdminPanelSettingsOutlined'
import TrashIcon from '@mui/icons-material/DeleteOutlined'
import FilesIcon from '@mui/icons-material/FolderOutlined'
import SharedIcon from '@mui/icons-material/PeopleOutlined'
import RecentIcon from '@mui/icons-material/ScheduleOutlined'
import SettingsIcon from '@mui/icons-material/SettingsOutlined'
import StarredIcon from '@mui/icons-material/StarBorderOutlined'
import type { SvgIconProps } from '@mui/material/SvgIcon'
import type { ComponentType } from 'react'
import { paths } from '@/app/paths'
import type { SessionUser } from '@/app/session'
import type { PlainMessageKey } from '@/i18n'

interface NavItem {
  label: PlainMessageKey
  to: string
  icon: ComponentType<SvgIconProps>
}

const files: NavItem = { label: 'common.myFiles', to: paths.files, icon: FilesIcon }
const shared: NavItem = { label: 'common.shared', to: paths.shared, icon: SharedIcon }
const recent: NavItem = { label: 'common.recent', to: paths.recent, icon: RecentIcon }
const starred: NavItem = { label: 'common.starred', to: paths.starred, icon: StarredIcon }
const trash: NavItem = { label: 'common.trash', to: paths.trash, icon: TrashIcon }
const settings: NavItem = { label: 'common.settings', to: paths.settings, icon: SettingsIcon }
const admin: NavItem = { label: 'common.administration', to: paths.admin, icon: AdminIcon }

export const bottomNavItems = [files, shared, recent, starred]
/** Primary items that the account sheet holds on mobile. */
export const accountSheetNavItems = [trash]
export const primaryNavItems = [...bottomNavItems, ...accountSheetNavItems]

export const secondaryNavItems = (role: SessionUser['role']) => (role === 'admin' ? [settings, admin] : [settings])

export function isActive(item: NavItem, pathname: string) {
  // Vaults are listed in My Files.
  if (item === files && pathname.startsWith(`${paths.vault}/`)) return true
  return pathname === item.to || pathname.startsWith(`${item.to}/`)
}
