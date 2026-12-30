import Box from '@mui/material/Box'
import Drawer from '@mui/material/Drawer'
import Typography from '@mui/material/Typography'
import { type ReactNode, useId } from 'react'
import { radius } from '@/theme/tokens'

export interface BottomSheetProps {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
}

export function BottomSheet({ open, onClose, title, children }: BottomSheetProps) {
  const titleId = useId()
  return (
    <Drawer
      anchor="bottom"
      open={open}
      onClose={onClose}
      // Drawers are below dialogs by default, which hides a sheet opened from one.
      sx={{ zIndex: 'modal' }}
      slotProps={{
        paper: {
          role: 'dialog',
          'aria-modal': true,
          'aria-labelledby': titleId,
          sx: {
            maxHeight: '85dvh',
            bgcolor: 'background.elevated',
            borderRadius: `${radius.sheet}px ${radius.sheet}px 0 0`,
            pb: 'max(8px, env(safe-area-inset-bottom))',
          },
        },
      }}
    >
      <Box aria-hidden sx={{ width: 36, height: 4, borderRadius: 2, bgcolor: 'action.disabled', opacity: 0.5, mx: 'auto', mt: 1 }} />
      <Typography id={titleId} variant="h3" component="h2" noWrap sx={{ px: 2.5, pt: 1.5, pb: 1, flexShrink: 0 }}>
        {title}
      </Typography>
      {children}
    </Drawer>
  )
}
