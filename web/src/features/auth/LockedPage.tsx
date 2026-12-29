import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { type SubmitEvent, useState } from 'react'
import { type SessionState, useSession } from '@/app/session'
import { PasswordField } from '@/components/common/PasswordField'
import { AuthLayout } from '@/components/layout/AuthLayout'
import { useAction } from '@/hooks/useAction'
import { type PlainMessageKey, useT } from '@/i18n'
import type { LockReason } from '@/services/auth/unlock'
import { cleanText } from '@/utils/foreignText'
import { SignOutButton } from './SignOutButton'

type LockedState = Extract<SessionState, { status: 'locked' }>

function PasswordUnlock({ username }: { username: string }) {
  const t = useT()
  const { unlockWithPassword } = useSession()
  const { busy, error, run } = useAction()
  const [password, setPassword] = useState('')

  const submit = (event: SubmitEvent) => {
    event.preventDefault()
    void run(() => unlockWithPassword(password))
  }

  return (
    <AuthLayout
      title={t('auth.unlockFiles')}
      description={t('auth.enterPasswordFor', { username: cleanText(username) })}
      footer={<SignOutButton />}
    >
      <Stack component="form" noValidate spacing={2} onSubmit={submit}>
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
        <PasswordField
          label={t('common.password')}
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
    </AuthLayout>
  )
}

const PROBLEMS: Record<
  Exclude<LockReason, 'password'>,
  { title: PlainMessageKey; message: PlainMessageKey; advice: PlainMessageKey }
> = {
  'key-changed': {
    title: 'auth.keyChanged',
    message: 'auth.keyChangedMessage',
    advice: 'auth.keyChangedAdvice',
  },
  'rolled-back': {
    title: 'auth.rolledBack',
    message: 'auth.rolledBackMessage',
    advice: 'auth.rolledBackAdvice',
  },
  'other-account': {
    title: 'auth.otherAccount',
    message: 'auth.otherAccountMessage',
    advice: 'auth.otherAccountAdvice',
  },
  damaged: {
    title: 'auth.damaged',
    message: 'auth.damagedMessage',
    advice: 'auth.damagedAdvice',
  },
  'no-storage': {
    title: 'auth.noStorage',
    message: 'auth.noStorageMessage',
    advice: 'auth.noStorageAdvice',
  },
}

export function LockedPage({ state: { reason, user } }: { state: LockedState }) {
  const t = useT()
  const { refresh } = useSession()
  const { busy, error, run } = useAction()
  if (reason === 'password') return <PasswordUnlock username={user.username} />

  const { title, message, advice } = PROBLEMS[reason]
  return (
    <AuthLayout title={t(title)} footer={<SignOutButton />}>
      <Stack spacing={2}>
        <Alert severity="error" variant="outlined">
          {t(message)}
        </Alert>
        <Typography variant="body2">{t(advice)}</Typography>
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
        <Button variant="contained" loading={busy} onClick={() => void run(refresh)}>
          {t('common.tryAgain')}
        </Button>
      </Stack>
    </AuthLayout>
  )
}
