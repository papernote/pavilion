import LinearProgress from '@mui/material/LinearProgress'

export interface UsageBarProps {
  /** Percent. */
  value: number
  label: string
  color?: 'primary' | 'error'
}

/** Shows how much of a limited space is used. */
export const UsageBar = ({ value, label, color = 'primary' }: UsageBarProps) => (
  <LinearProgress variant="determinate" value={value} color={color} aria-label={label} sx={{ borderRadius: 2, bgcolor: 'action.selected' }} />
)
