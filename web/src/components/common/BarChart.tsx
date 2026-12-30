import Box from '@mui/material/Box'
import Tooltip from '@mui/material/Tooltip'
import Typography from '@mui/material/Typography'
import { currentLanguage } from '@/i18n'

export interface Bar {
  id: string
  value: number
  /** Shown while pointing at the bar. */
  detail: string
}

interface BarChartProps {
  label: string
  bars: readonly Bar[]
}

/** One series over time, whose first and last ids label the axis; pair it with a table for screen readers. */
export function BarChart({ label, bars }: BarChartProps) {
  const max = Math.max(0, ...bars.map(({ value }) => value))
  return (
    <Box role="img" aria-label={label}>
      <Typography variant="caption" component="div" sx={{ color: 'text.secondary' }}>
        {max.toLocaleString(currentLanguage())}
      </Typography>
      <Box sx={{ display: 'flex', height: 140, borderTop: 1, borderBottom: 1, borderColor: 'divider' }}>
        {bars.map(({ id, value, detail }) => (
          <Tooltip key={id} title={detail} enterTouchDelay={0}>
            <Box
              sx={{
                flex: 1,
                minWidth: 0,
                px: '1px',
                display: 'flex',
                alignItems: 'flex-end',
                justifyContent: 'center',
                '&:hover': { bgcolor: 'action.hover' },
              }}
            >
              <Box
                sx={{
                  width: 1,
                  maxWidth: 24,
                  height: max === 0 ? 0 : `${(value / max) * 100}%`,
                  minHeight: value > 0 ? 2 : 0,
                  bgcolor: 'primary.main',
                  borderRadius: '4px 4px 0 0',
                }}
              />
            </Box>
          </Tooltip>
        ))}
      </Box>
      <Box sx={{ display: 'flex', justifyContent: 'space-between', mt: 0.5, color: 'text.secondary' }}>
        <Typography variant="caption">{bars[0]?.id}</Typography>
        <Typography variant="caption">{bars.at(-1)?.id}</Typography>
      </Box>
    </Box>
  )
}
