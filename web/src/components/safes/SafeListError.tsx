import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import { safeSessions } from '@/features/safes/safeSession'
import { useT } from '@/i18n'

/** Shown above the files, which stay usable without the vaults. */
export function SafeListError() {
  const t = useT()
  return (
    <Alert
      severity="error"
      variant="outlined"
      sx={{ mb: 2 }}
      action={
        <Button color="inherit" size="small" onClick={() => void safeSessions.reload()}>
          {t('common.tryAgain')}
        </Button>
      }
    >
      {t('safes.loadFailed')}
    </Alert>
  )
}
