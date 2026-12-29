import Box from '@mui/material/Box'
import CircularProgress from '@mui/material/CircularProgress'
import type { ReactNode } from 'react'

export interface ProgressRingProps {
  /** Percent. */
  value: number
  /** Announced as the name of the progress; without it, the ring is only decoration. */
  label?: string
  size?: number
  /** Shown in the middle, for example an icon. */
  children?: ReactNode
}

export const ProgressRing = ({ value, label, size = 36, children }: ProgressRingProps) => (
  <Box
    aria-hidden={label === undefined || undefined}
    sx={{ position: 'relative', display: 'grid', placeItems: 'center', width: size, height: size, flexShrink: 0, color: 'primary.main' }}
  >
    <CircularProgress
      variant="determinate"
      enableTrackSlot
      value={value}
      color="inherit"
      size={size}
      thickness={3.5}
      aria-label={label}
      sx={{ position: 'absolute', inset: 0 }}
    />
    {children}
  </Box>
)
