import Box from '@mui/material/Box'
import LinearProgress from '@mui/material/LinearProgress'
import Typography from '@mui/material/Typography'
import { CategoryIcon } from '@/components/files/FileIcon'
import type { Transfer } from '@/features/transfers/transfers'
import { useT } from '@/i18n'
import { iconSize, radius } from '@/theme/tokens'
import { TransferActions } from './TransferActions'
import { TransferStateIcon } from './TransferStateIcon'
import { TILE } from './tile'

const BADGE = 14

const badgeColor = { attention: 'error', active: 'primary', waiting: null, skipped: null } as const

/** The type of the file, with the state of an unfinished transfer in the corner. */
function TransferIcon({ transfer: { category, state, direction } }: { transfer: Transfer }) {
  const color = state === 'done' ? null : badgeColor[state]
  return (
    <Box
      aria-hidden
      sx={{
        position: 'relative',
        display: 'grid',
        placeItems: 'center',
        width: TILE,
        height: TILE,
        flexShrink: 0,
        borderRadius: `${radius.control}px`,
        bgcolor: 'action.hover',
      }}
    >
      <CategoryIcon category={category} size={iconSize.small + 2} />
      {state !== 'done' && (
        <Box
          sx={{
            position: 'absolute',
            right: -6,
            bottom: -6,
            display: 'grid',
            placeItems: 'center',
            width: BADGE,
            height: BADGE,
            boxSizing: 'content-box',
            border: 2,
            borderColor: 'background.elevated',
            borderRadius: '50%',
            bgcolor: color ? `${color}.main` : 'text.secondary',
          }}
        >
          <TransferStateIcon
            state={state}
            direction={direction}
            size={10}
            color={color ? `${color}.contrastText` : 'background.elevated'}
          />
        </Box>
      )}
    </Box>
  )
}

export function TransferRow({ transfer }: { transfer: Transfer }) {
  const t = useT()
  const { name, detail, state, progress, onCancel } = transfer
  const isQuiet = state === 'waiting' || state === 'skipped'
  return (
    <Box
      component="li"
      sx={{ display: 'flex', alignItems: 'center', gap: 1.75, pl: 2, pr: onCancel ? 1 : 2, py: 1, minHeight: 60 }}
    >
      <TransferIcon transfer={transfer} />
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <Typography
          variant="body2"
          noWrap
          title={name}
          sx={{ color: isQuiet ? 'text.secondary' : 'text.primary' }}
        >
          {name}
        </Typography>
        {progress !== null && (
          <LinearProgress
            variant="determinate"
            value={progress}
            aria-label={t('transfers.progressOf', { name })}
            sx={{ height: 3, borderRadius: 2, my: 0.5, bgcolor: 'action.selected', '& .MuiLinearProgress-bar': { borderRadius: 2 } }}
          />
        )}
        <Typography
          variant="caption"
          component="p"
          sx={{
            color: state === 'attention' ? 'error.main' : 'text.secondary',
            fontVariantNumeric: 'tabular-nums',
            overflowWrap: 'anywhere',
          }}
        >
          {detail}
        </Typography>
      </Box>
      <TransferActions transfer={transfer} />
    </Box>
  )
}
