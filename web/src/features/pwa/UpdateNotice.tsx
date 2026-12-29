import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Snackbar from '@mui/material/Snackbar'
import { useState } from 'react'
import { useT } from '@/i18n'
import { useUpdateState } from '@/services/pwa/updates'
import { safeArea } from '@/theme/tokens'

export function UpdateNotice({ onReload = () => window.location.reload() }: { onReload?: () => void }) {
  const t = useT()
  const { available, held } = useUpdateState()
  const [dismissed, setDismissed] = useState(false)
  // A reload would lose the secret of a public link.
  const isPublicLink = window.location.pathname.startsWith('/s/')
  return (
    <Snackbar
      open={available && !dismissed && !isPublicLink}
      anchorOrigin={{ vertical: 'top', horizontal: 'center' }}
      sx={{ mt: safeArea.top }}
    >
      <Alert
        role="status"
        severity="info"
        variant="outlined"
        sx={{
          bgcolor: 'background.elevated',
          color: 'text.primary',
          borderColor: 'divider',
          boxShadow: '0 4px 16px rgba(0, 0, 0, 0.12)',
          flexWrap: { xs: 'wrap', sm: 'nowrap' },
        }}
        action={
          <>
            <Button size="small" color="inherit" onClick={() => setDismissed(true)}>
              {t('app.later')}
            </Button>
            <Button size="small" disabled={held} onClick={onReload}>
              {t('app.reload')}
            </Button>
          </>
        }
      >
        {t(held ? 'app.updateReadyLater' : 'app.updateReady')}
      </Alert>
    </Snackbar>
  )
}
