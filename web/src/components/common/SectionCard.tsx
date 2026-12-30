import Box from '@mui/material/Box'
import Paper from '@mui/material/Paper'
import Typography from '@mui/material/Typography'
import { type ReactNode, useId } from 'react'
import { radius } from '@/theme/tokens'

interface SectionCardProps {
  title: string
  description?: ReactNode
  actions?: ReactNode
  children?: ReactNode
}

export function SectionCard({ title, description, actions, children, decoration }: SectionCardProps & { decoration?: ReactNode }) {
  const titleId = useId()
  return (
    <Paper
      component="section"
      variant="outlined"
      aria-labelledby={titleId}
      sx={{ borderRadius: `${radius.surface}px` }}
    >
      <Box sx={{ position: 'relative', display: 'flex', flexWrap: 'wrap', gap: 2, alignItems: 'center', justifyContent: 'space-between', px: { xs: 2, md: 3 }, py: 2 }}>
        {decoration}
        <Box sx={{ minWidth: 0 }}>
          <Typography id={titleId} variant="h2">
            {title}
          </Typography>
          {description && (
            <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.25 }}>
              {description}
            </Typography>
          )}
        </Box>
        {actions}
      </Box>
      {children && <Box sx={{ px: { xs: 2, md: 3 }, py: { xs: 2, md: 2.5 }, borderTop: 1, borderColor: 'divider' }}>{children}</Box>}
    </Paper>
  )
}

interface SettingRowProps {
  label: ReactNode
  description?: ReactNode
  /** The control needs its own accessible name. */
  control: ReactNode
}

export function SettingRow({ label, description, control }: SettingRowProps) {
  return (
    <Box
      sx={{
        display: 'flex',
        flexWrap: 'wrap',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 1.5,
        py: 1.5,
        '&:first-of-type': { pt: 0 },
        '&:last-of-type': { pb: 0 },
        '& + &': { borderTop: 1, borderColor: 'divider' },
      }}
    >
      <Box sx={{ minWidth: 0 }}>
        <Typography variant="body2" sx={{ fontWeight: 550 }}>
          {label}
        </Typography>
        {description && (
          <Typography variant="caption" component="p" sx={{ color: 'text.secondary' }}>
            {description}
          </Typography>
        )}
      </Box>
      {control}
    </Box>
  )
}

/** A titled group inside a SectionCard, separated from the group above it. */
export function SubSection({ title, description, actions, children }: SectionCardProps) {
  const titleId = useId()
  return (
    <Box component="section" aria-labelledby={titleId} sx={{ '& + &': { mt: 2.5, pt: 2.5, borderTop: 1, borderColor: 'divider' } }}>
      <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 2, alignItems: 'center', justifyContent: 'space-between' }}>
        <Box sx={{ minWidth: 0 }}>
          <Typography id={titleId} variant="h3">
            {title}
          </Typography>
          {description && (
            <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.25 }}>
              {description}
            </Typography>
          )}
        </Box>
        {actions}
      </Box>
      {children && <Box sx={{ mt: 0.5 }}>{children}</Box>}
    </Box>
  )
}
