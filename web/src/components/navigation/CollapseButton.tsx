import PanelIcon from '@mui/icons-material/MenuOpenOutlined'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import { useT } from '@/i18n'
import { iconSize } from '@/theme/tokens'

export interface CollapseButtonProps {
  collapsed: boolean
  onToggle: () => void
}

export function CollapseButton({ collapsed, onToggle }: CollapseButtonProps) {
  const t = useT()
  const label = t(collapsed ? 'app.expandSidebar' : 'app.collapseSidebar')
  return (
    <Tooltip title={label} placement={collapsed ? 'right' : 'top'}>
      <IconButton aria-label={label} aria-expanded={!collapsed} onClick={onToggle} sx={{ flexShrink: 0, color: 'text.secondary' }}>
        <PanelIcon sx={{ fontSize: iconSize.medium, transform: collapsed ? 'scaleX(-1)' : 'none' }} />
      </IconButton>
    </Tooltip>
  )
}
