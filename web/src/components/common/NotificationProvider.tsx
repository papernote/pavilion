import CloseIcon from '@mui/icons-material/Close'
import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import IconButton from '@mui/material/IconButton'
import Snackbar from '@mui/material/Snackbar'
import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useT } from '@/i18n'
import { onVaultChange, peekVault } from '@/services/vault/session'
import { layout } from '@/theme/tokens'
import { type Notification, NotificationContext, type Notify } from './notifications'

type Queued = Notification & { id: number }

let nextId = 0

export function NotificationProvider({ children }: { children: ReactNode }) {
  const t = useT()
  const isMobile = useIsMobile()
  const [queue, setQueue] = useState<Queued[]>([])
  const [closing, setClosing] = useState(false)
  const current = queue[0]

  const notify = useCallback<Notify>((notification) => {
    const entry = typeof notification === 'string' ? { message: notification } : notification
    nextId += 1
    const id = nextId
    setQueue((entries) => [...entries, { ...entry, id }])
  }, [])

  // Messages can contain file names, which must not outlive the session of their owner.
  useEffect(() => {
    let userId = peekVault()?.userId
    return onVaultChange(() => {
      const next = peekVault()?.userId
      if (userId !== undefined && next !== userId) {
        setQueue([])
        setClosing(false)
      }
      userId = next
    })
  }, [])

  return (
    <NotificationContext value={notify}>
      {children}
      {current && (
        <Snackbar
          key={current.id}
          open={!closing}
          autoHideDuration={current.stays ? null : current.severity === 'error' || current.action ? 10_000 : 5_000}
          onClose={(_event, reason) => {
            if (reason !== 'clickaway') setClosing(true)
          }}
          anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
          slotProps={{
            transition: {
              onExited: () => {
                setQueue((entries) => entries.slice(1))
                setClosing(false)
              },
            },
          }}
          sx={
            isMobile
              ? { bottom: `calc(${layout.bottomNavHeight + 12}px + env(safe-area-inset-bottom))` }
              : undefined
          }
        >
          <Alert
            role={current.severity === 'error' ? 'alert' : 'status'}
            severity={current.severity ?? 'success'}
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
                {current.action && (
                  <Button
                    size="small"
                    onClick={() => {
                      current.action?.onSelect()
                      setClosing(true)
                    }}
                  >
                    {current.action.label}
                  </Button>
                )}
                <IconButton size="small" aria-label={t('common.dismiss')} onClick={() => setClosing(true)}>
                  <CloseIcon fontSize="small" />
                </IconButton>
              </>
            }
          >
            {current.message}
          </Alert>
        </Snackbar>
      )}
    </NotificationContext>
  )
}
