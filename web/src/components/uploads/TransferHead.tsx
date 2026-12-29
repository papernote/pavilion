import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import { ProgressRing } from '@/components/common/ProgressRing'
import type { TransferSummary } from '@/features/transfers/transfers'
import { useT } from '@/i18n'
import { iconSize } from '@/theme/tokens'
import { TransferStateIcon } from './TransferStateIcon'
import { TILE } from './tile'

export interface TransferHeadProps {
  summary: TransferSummary
  /** Buttons at the end. */
  children?: ReactNode
}

export function TransferHead({ summary, children }: TransferHeadProps) {
  const t = useT()
  const { state, direction, progress, title } = summary
  const isActive = state === 'active'
  return (
    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.75, width: '100%', pl: 2, pr: children ? 1 : 2, minHeight: 56 }}>
      <Box sx={{ display: 'grid', placeItems: 'center', width: TILE, flexShrink: 0 }}>
        {isActive ? (
          <ProgressRing value={progress} label={t('transfers.totalProgress')} size={28}>
            <TransferStateIcon state={state} direction={direction} size={16} />
          </ProgressRing>
        ) : (
          <TransferStateIcon state={state} direction={direction} size={iconSize.medium} />
        )}
      </Box>
      <Typography role="status" variant="body2" noWrap sx={{ flex: 1, minWidth: 0, textAlign: 'left', fontWeight: 550 }}>
        {title}
      </Typography>
      {isActive && (
        <Typography variant="caption" sx={{ color: 'text.secondary', fontVariantNumeric: 'tabular-nums' }}>
          {t('transfers.percent', { value: Math.floor(progress) })}
        </Typography>
      )}
      {children && <Box sx={{ display: 'flex', flexShrink: 0, color: 'text.secondary' }}>{children}</Box>}
    </Box>
  )
}
