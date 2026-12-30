import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { type SubmitEvent, useState } from 'react'
import { PasswordField } from '@/components/common/PasswordField'
import { describeSafeError } from '@/features/safes/errors'
import { safeSessions } from '@/features/safes/safeSession'
import { useT } from '@/i18n'

/** Shows nothing of the vault; whoever renders it notices the unlocked vault through useOpenSafe. */
export function SafeUnlockForm({ safeId }: { safeId: string }) {
  const t = useT()
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async (event: SubmitEvent) => {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await safeSessions.unlock(safeId, password)
    } catch (cause) {
      setError(describeSafeError(cause))
      setBusy(false)
    }
  }

  return (
    <Stack component="form" noValidate spacing={2} onSubmit={(event) => void submit(event)}>
      <Typography variant="body2" sx={{ color: 'text.secondary' }}>
        {t('safes.unlockHint')}
      </Typography>
      {safeSessions.isClosing(safeId) && (
        <Alert severity="info" variant="outlined">
          {t('safes.finishingTransfers')}
        </Alert>
      )}
      {error && (
        <Alert severity="error" variant="outlined">
          {error}
        </Alert>
      )}
      <PasswordField
        label={t('safes.password')}
        autoComplete="current-password"
        autoFocus
        value={password}
        disabled={busy}
        onValueChange={setPassword}
      />
      <Button type="submit" variant="contained" loading={busy} disabled={!password}>
        {t('safes.unlock')}
      </Button>
    </Stack>
  )
}
