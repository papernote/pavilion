import CloseIcon from '@mui/icons-material/Close'
import Box from '@mui/material/Box'
import Dialog, { type DialogProps } from '@mui/material/Dialog'
import DialogActions from '@mui/material/DialogActions'
import DialogContent from '@mui/material/DialogContent'
import DialogContentText from '@mui/material/DialogContentText'
import DialogTitle from '@mui/material/DialogTitle'
import IconButton from '@mui/material/IconButton'
import { type ReactNode, type SubmitEvent, useId } from 'react'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useT } from '@/i18n'

export interface ResponsiveDialogProps {
  open: boolean
  onClose: () => void
  title: ReactNode
  description?: ReactNode
  children?: ReactNode
  actions?: ReactNode
  maxWidth?: DialogProps['maxWidth']
  /** Blocks dismissal while work is in progress. */
  busy?: boolean
  /** Renders the dialog as a form so Enter submits it. */
  onSubmit?: () => void
}

export function ResponsiveDialog({
  open,
  onClose,
  title,
  description,
  children,
  actions,
  maxWidth = 'xs',
  busy = false,
  onSubmit,
}: ResponsiveDialogProps) {
  const t = useT()
  const isMobile = useIsMobile()
  const titleId = useId()
  const descriptionId = useId()
  const close = () => {
    if (!busy) onClose()
  }
  const submit = (event: SubmitEvent) => {
    event.preventDefault()
    event.stopPropagation()
    if (!busy) onSubmit?.()
  }

  return (
    <Dialog
      open={open}
      onClose={close}
      fullWidth
      fullScreen={isMobile}
      maxWidth={maxWidth}
      aria-labelledby={titleId}
      aria-describedby={description ? descriptionId : undefined}
    >
      <Box
        component={onSubmit ? 'form' : 'div'}
        noValidate={onSubmit ? true : undefined}
        onSubmit={onSubmit ? submit : undefined}
        sx={{ display: 'flex', flexDirection: 'column', minHeight: 0, flex: 1 }}
      >
        <Box sx={{ display: 'flex', alignItems: 'center', pr: 1.5 }}>
          <DialogTitle id={titleId} sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
            {title}
          </DialogTitle>
          <IconButton aria-label={t('common.close')} onClick={close} disabled={busy}>
            <CloseIcon />
          </IconButton>
        </Box>
        <DialogContent>
          {description && (
            <DialogContentText id={descriptionId} variant="body2" sx={{ mb: children ? 2 : 0 }}>
              {description}
            </DialogContentText>
          )}
          {children}
        </DialogContent>
        {actions && <DialogActions>{actions}</DialogActions>}
      </Box>
    </Dialog>
  )
}
