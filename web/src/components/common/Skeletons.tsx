import Box from '@mui/material/Box'
import Skeleton from '@mui/material/Skeleton'
import type { ReactNode } from 'react'
import { useElapsed } from '@/hooks/useElapsed'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { LOADING_DELAY, useReportLoading } from './loadingGate'

/** Takes no space at first, so that quick loads neither flash nor give the page a scrollbar for a moment. */
function Loading({ label, children }: { label: string | undefined; children: ReactNode }) {
  const t = useT()
  const isSlow = useElapsed(LOADING_DELAY)
  useReportLoading()
  return (
    <Box role="status" aria-label={label ?? t('common.loading')}>
      {isSlow && (
        <Box aria-hidden sx={motion.fade}>
          {children}
        </Box>
      )}
    </Box>
  )
}

export function ListSkeleton({ rows = 3, label }: { rows?: number; label?: string }) {
  return (
    <Loading label={label}>
      {Array.from({ length: rows }, (_, row) => (
        <Box key={row} sx={{ display: 'flex', alignItems: 'center', gap: 2, height: 56 }}>
          <Skeleton variant="rounded" width={28} height={28} />
          <Skeleton sx={{ flex: 1, maxWidth: `${60 - (row % 3) * 12}%` }} />
          <Skeleton width={72} sx={{ ml: 'auto', display: { xs: 'none', md: 'block' } }} />
        </Box>
      ))}
    </Loading>
  )
}

export function GridSkeleton({ items = 8, label }: { items?: number; label?: string }) {
  return (
    <Loading label={label}>
      <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: 'repeat(auto-fill, minmax(140px, 1fr))' }}>
        {Array.from({ length: items }, (_, item) => (
          <Skeleton key={item} variant="rounded" height={132} />
        ))}
      </Box>
    </Loading>
  )
}

export function PageSkeleton() {
  const t = useT()
  const isSlow = useElapsed(LOADING_DELAY)
  return (
    <Box sx={{ p: { xs: 2, md: 4 } }}>
      {isSlow && <Skeleton width={180} height={36} sx={{ mb: 3, ...motion.fade }} />}
      <ListSkeleton label={t('common.loadingPage')} />
    </Box>
  )
}
