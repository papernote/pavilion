import LinearProgress from '@mui/material/LinearProgress'

interface UsageBarProps {
  /** Percent. */
  value: number
  label: string
  color?: 'primary' | 'error'
}

export const UsageBar = ({ value, label, color = 'primary' }: UsageBarProps) => (
  <LinearProgress variant="determinate" value={value} color={color} aria-label={label} sx={{ borderRadius: 2, bgcolor: 'action.selected' }} />
)
