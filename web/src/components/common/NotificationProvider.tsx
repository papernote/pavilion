import CloseIcon from '@mui/icons-material/Close'
import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import IconButton from '@mui/material/IconButton'
import Snackbar from '@mui/material/Snackbar'
import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useT } from '@/i18n'
import { onVaultChange, peekVault } from '@/services/vault/session'
import { layout, safeArea } from '@/theme/tokens'
import { type Notification, NotificationContext, type Notify } from './notifications'

type Shown = Notification & { id: number }

let nextId = 0

interface NotificationItemProps {
  notification: Notification
  /** Called after the closing animation. */
  onClosed: () => void
}

function NotificationItem({ notification: { message, severity = 'success', action, stays }, onClosed }: NotificationItemProps) {
  const t = useT()
  const [open, setOpen] = useState(true)
  return (
    <Snackbar
      open={open}
      autoHideDuration={stays ? null : severity === 'error' || action ? 6_000 : 3_000}
      onClose={(_event, reason) => {
        if (reason !== 'clickaway') setOpen(false)
      }}
      slotProps={{ transition: { onExited: onClosed } }}
      // The stack places the message instead.
      sx={{ position: 'static', transform: 'none', maxWidth: '100%', pointerEvents: 'auto' }}
    >
      <Alert
        role={severity === 'error' ? 'alert' : 'status'}
        severity={severity}
        variant="outlined"
        sx={{
          width: '100%',
          alignItems: 'center',
          bgcolor: 'background.elevated',
          color: 'text.primary',
          borderColor: 'divider',
          boxShadow: '0 4px 16px rgba(0, 0, 0, 0.12)',
          '& .MuiAlert-action': { pt: 0, alignItems: 'center' },
        }}
        action={
          <>
            {action && (
              <Button
                size="small"
                onClick={() => {
                  action.onSelect()
                  setOpen(false)
                }}
              >
                {action.label}
              </Button>
            )}
            <IconButton size="small" aria-label={t('common.dismiss')} onClick={() => setOpen(false)}>
              <CloseIcon fontSize="small" />
            </IconButton>
          </>
        }
      >
        {message}
      </Alert>
    </Snackbar>
  )
}

export function NotificationProvider({ children }: { children: ReactNode }) {
  const isMobile = useIsMobile()
  const [shown, setShown] = useState<Shown[]>([])

  const notify = useCallback<Notify>((notification) => {
    const entry = typeof notification === 'string' ? { message: notification } : notification
    nextId += 1
    const id = nextId
    setShown((entries) => [...entries, { ...entry, id }])
  }, [])

  // Messages can contain file names, which must not outlive the session of their owner.
  useEffect(() => {
    let userId = peekVault()?.userId
    return onVaultChange(() => {
      const next = peekVault()?.userId
      if (userId !== undefined && next !== userId) setShown([])
      userId = next
    })
  }, [])

  return (
    <NotificationContext value={notify}>
      {children}
      {shown.length > 0 && (
        <Box
          sx={{
            position: 'fixed',
            left: 8,
            right: 8,
            bottom: isMobile ? `calc(${layout.bottomNavHeight + 12}px + ${safeArea.bottom})` : 24,
            zIndex: 'snackbar',
            display: 'flex',
            flexDirection: 'column',
            alignItems: { xs: 'stretch', sm: 'center' },
            gap: 1,
            // The stack is wider than its messages and must not block the page beside them.
            pointerEvents: 'none',
          }}
        >
          {shown.map(({ id, ...notification }) => (
            <NotificationItem
              key={id}
              notification={notification}
              onClosed={() => setShown((entries) => entries.filter((entry) => entry.id !== id))}
            />
          ))}
        </Box>
      )}
    </NotificationContext>
  )
}
