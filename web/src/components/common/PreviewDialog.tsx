import CloseIcon from '@mui/icons-material/Close'
import Box from '@mui/material/Box'
import Dialog from '@mui/material/Dialog'
import IconButton from '@mui/material/IconButton'
import Typography from '@mui/material/Typography'
import { type ReactNode, useId } from 'react'
import { useT } from '@/i18n'
import { layout } from '@/theme/tokens'

export interface PreviewDialogProps {
  open: boolean
  onClose: () => void
  title: string
  actions?: ReactNode
  children: ReactNode
}

export function PreviewDialog({ open, onClose, title, actions, children }: PreviewDialogProps) {
  const t = useT()
  const titleId = useId()
  return (
    <Dialog fullScreen open={open} onClose={onClose} aria-labelledby={titleId}>
      <Box
        component="header"
        sx={{
          display: 'flex',
          alignItems: 'center',
          gap: 1,
          px: 1.5,
          minHeight: { xs: layout.mobileTopBarHeight, md: layout.topBarHeight },
          flexShrink: 0,
          borderBottom: 1,
          borderColor: 'divider',
        }}
      >
        <IconButton aria-label={t('common.closePreview')} onClick={onClose}>
          <CloseIcon />
        </IconButton>
        <Typography id={titleId} variant="h2" noWrap sx={{ flex: 1, minWidth: 0 }}>
          {title}
        </Typography>
        {actions}
      </Box>
      <Box sx={{ flex: 1, minHeight: 0, overflow: 'auto', bgcolor: 'background.default' }}>{children}</Box>
    </Dialog>
  )
}
