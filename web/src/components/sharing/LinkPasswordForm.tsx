import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { type SubmitEvent, useState } from 'react'
import { PasswordField } from '@/components/common/PasswordField'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'

export function LinkPasswordForm({ onUnlock }: { onUnlock: (password: string) => Promise<void> }) {
  const t = useT()
  const { busy, error, run } = useAction()
  const [password, setPassword] = useState('')

  const submit = (event: SubmitEvent) => {
    event.preventDefault()
    if (password && !busy) void run(() => onUnlock(password), { forbidden: t('sharing.linkPasswordWrong') })
  }

  return (
    <Stack component="form" noValidate spacing={2} onSubmit={submit} sx={{ maxWidth: 400 }}>
      <Typography variant="body2" sx={{ color: 'text.secondary' }}>
        {t('sharing.linkPasswordAsk')}
      </Typography>
      {error && (
        <Alert severity="error" variant="outlined">
          {error}
        </Alert>
      )}
      <PasswordField
        label={t('sharing.linkPassword')}
        autoComplete="current-password"
        autoFocus
        value={password}
        disabled={busy}
        onValueChange={setPassword}
      />
      <Button type="submit" variant="contained" loading={busy} disabled={!password}>
        {t('auth.unlock')}
      </Button>
    </Stack>
  )
}
