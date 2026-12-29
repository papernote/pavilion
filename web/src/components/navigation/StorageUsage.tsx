import StorageIcon from '@mui/icons-material/StorageOutlined'
import Box from '@mui/material/Box'
import CircularProgress from '@mui/material/CircularProgress'
import Tooltip from '@mui/material/Tooltip'
import Typography from '@mui/material/Typography'
import { UsageBar } from '@/components/common/UsageBar'
import { useT } from '@/i18n'
import { iconSize, layout } from '@/theme/tokens'
import { fadingLabel } from './fadingLabel'
import { useStorage } from './useStorage'

const RING = 36
// The bar keeps its width while the sidebar closes over it.
const BAR_WIDTH = layout.sidebarWidth - 24

/** A bar with the numbers in the open sidebar, and a ring in the collapsed one. */
export function StorageUsage({ collapsed }: { collapsed: boolean }) {
  const t = useT()
  const { percent, label, text, color } = useStorage()
  if (percent === null) return <PlainUsage label={label} collapsed={collapsed} />
  const ring = { size: RING, thickness: 4, variant: 'determinate' } as const
  return (
    <Tooltip title={collapsed ? label : ''} placement="right">
      <Box role="group" aria-label={t('app.storage')} sx={{ position: 'relative', height: 52 }}>
        <Box
          sx={{
            position: 'absolute',
            inset: 0,
            minWidth: BAR_WIDTH,
            px: '13px',
            display: 'flex',
            flexDirection: 'column',
            justifyContent: 'center',
            gap: 1,
            ...fadingLabel(collapsed),
          }}
        >
          <Typography variant="caption" aria-hidden sx={{ display: 'flex', justifyContent: 'space-between', color: 'text.secondary', lineHeight: 1 }}>
            <span>{text}</span>
            <span>{Math.round(percent)}%</span>
          </Typography>
          <UsageBar value={percent} color={color} label={label} />
        </Box>
        <Box
          sx={{
            position: 'absolute',
            top: (52 - RING) / 2,
            left: 6,
            display: 'grid',
            placeItems: 'center',
            width: RING,
            height: RING,
            ...fadingLabel(!collapsed),
          }}
        >
          <CircularProgress {...ring} value={100} aria-hidden sx={{ position: 'absolute', color: 'action.selected' }} />
          <CircularProgress {...ring} value={percent} color={color} aria-label={label} sx={{ position: 'absolute' }} />
          <Box component="span" aria-hidden sx={{ fontSize: '0.625rem', color: 'text.secondary' }}>
            {Math.round(percent)}%
          </Box>
        </Box>
      </Box>
    </Tooltip>
  )
}

/** Without a limit there is nothing to measure against. */
function PlainUsage({ label, collapsed }: { label: string; collapsed: boolean }) {
  const t = useT()
  return (
    <Tooltip title={collapsed ? label : ''} placement="right">
      <Box role="group" aria-label={t('app.storage')} sx={{ display: 'flex', alignItems: 'center', gap: '14px', px: '13px', height: 40, color: 'text.secondary' }}>
        <StorageIcon titleAccess={label} sx={{ fontSize: iconSize.medium, flexShrink: 0 }} />
        <Typography variant="caption" aria-hidden sx={fadingLabel(collapsed)}>
          {label}
        </Typography>
      </Box>
    </Tooltip>
  )
}
