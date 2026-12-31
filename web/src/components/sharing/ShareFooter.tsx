import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'

/** Says in one line what is about to be shared, next to the button that does it. */
export const ShareFooter = ({ summary, children }: { summary: ReactNode; children: ReactNode }) => (
  <Box
    sx={{
      display: 'flex',
      flexDirection: { xs: 'column', sm: 'row' },
      alignItems: { sm: 'center' },
      justifyContent: 'space-between',
      gap: 2,
      pt: 2,
      borderTop: 1,
      borderColor: 'divider',
    }}
  >
    <Typography variant="caption" component="p" sx={{ color: 'text.secondary' }}>
      {summary}
    </Typography>
    <Box sx={{ display: 'flex', flexShrink: 0, '& > *': { flex: 1 } }}>{children}</Box>
  </Box>
)
