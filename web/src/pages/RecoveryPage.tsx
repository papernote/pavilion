import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import CircularProgress from '@mui/material/CircularProgress'
import Link from '@mui/material/Link'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { type SubmitEvent, useState } from 'react'
import { Link as RouterLink } from 'react-router'
import { paths } from '@/app/paths'
import { useSession } from '@/app/session'
import { AuthLayout } from '@/components/layout/AuthLayout'
import { useNewPassword } from '@/features/auth/newPassword'
import { NewPasswordFields } from '@/features/auth/NewPasswordFields'
import { RecoveryKeyStep } from '@/features/auth/RecoveryKeyStep'
import { useAction } from '@/hooks/useAction'
import { type PlainMessageKey, useT } from '@/i18n'
import type { Session } from '@/services/api/types'
import { ChangeNotAppliedError, isNotApplied } from '@/services/auth/errors'
import {
  finishRecovery,
  type PreparedRecovery,
  prepareRecovery,
  resolveRecovery,
  type StartedRecovery,
  startRecovery,
} from '@/services/auth/recovery'
import { useHoldUpdates } from '@/services/pwa/updates'

type Stage = 'key' | 'password' | 'new-key' | 'sending' | 'unknown' | 'failed'

const TITLES: Record<Stage, PlainMessageKey> = {
  key: 'auth.recoverYourAccount',
  password: 'auth.chooseNewPassword',
  'new-key': 'auth.saveNewRecoveryKey',
  sending: 'auth.recoveringAccount',
  unknown: 'auth.noAnswer',
  failed: 'auth.recoveryFailed',
}

export function Component() {
  const t = useT()
  const { openSession } = useSession()
  const { busy, error, setError, run } = useAction()
  const [stage, setStage] = useState<Stage>('key')
  const [username, setUsername] = useState('')
  const [recoveryKey, setRecoveryKey] = useState('')
  const [started, setStarted] = useState<StartedRecovery | null>(null)
  const [prepared, setPrepared] = useState<PreparedRecovery | null>(null)
  const password = useNewPassword()
  useHoldUpdates(prepared !== null)

  const submitKey = (event: SubmitEvent) => {
    event.preventDefault()
    if (!username.trim() || !recoveryKey.trim()) {
      setError(t('auth.recoveryDetailsMissing'))
      return
    }
    void run(
      async () => {
        setStarted(await startRecovery(username.trim().toLowerCase(), recoveryKey))
        setStage('password')
      },
      { unauthorized: t('auth.recoveryRejected') },
    )
  }

  const submitPassword = (event: SubmitEvent) => {
    event.preventDefault()
    if (!started || !password.validate()) return
    void run(async () => {
      setPrepared(await prepareRecovery(started, password.password))
      setStage('new-key')
    })
  }

  const send = (isRetry: boolean) => {
    if (!started || !prepared) return
    const request = isRetry ? resolveRecovery : finishRecovery
    setStage('sending')
    void run(async () => {
      let session: Session
      try {
        session = await request(started, prepared)
      } catch (cause) {
        // A failed check says nothing about the first request, which may even still be running.
        const isUnknown = isRetry ? !(cause instanceof ChangeNotAppliedError) : !isNotApplied(cause)
        setStage(isUnknown ? 'unknown' : 'failed')
        throw cause
      }
      await openSession(session)
    }, {
      unauthorized: isRetry ? t('auth.recoveryRetryRejected') : t('auth.recoveryKeyReplaced'),
    })
  }

  const failure = error && (
    <Alert severity="error" variant="outlined">
      {error}
    </Alert>
  )

  return (
    <AuthLayout
      title={t(TITLES[stage])}
      description={stage === 'key' && t('auth.recoveryDescription')}
      footer={
        (stage === 'key' || stage === 'unknown') && (
          <Link component={RouterLink} to={paths.login}>
            {t('auth.backToSignIn')}
          </Link>
        )
      }
    >
      {stage === 'key' && (
        <Stack component="form" noValidate spacing={2} onSubmit={submitKey}>
          {failure}
          <TextField
            fullWidth
            required
            autoFocus
            label={t('common.username')}
            value={username}
            disabled={busy}
            onChange={(event) => setUsername(event.target.value)}
            slotProps={{ htmlInput: { autoComplete: 'username', autoCapitalize: 'none', spellCheck: false } }}
          />
          <TextField
            fullWidth
            required
            multiline
            label={t('auth.recoveryKey')}
            value={recoveryKey}
            disabled={busy}
            onChange={(event) => setRecoveryKey(event.target.value)}
            helperText={t('auth.recoveryKeyFormat')}
            slotProps={{ htmlInput: { autoComplete: 'off', autoCapitalize: 'characters', spellCheck: false } }}
          />
          <Alert severity="warning" variant="outlined">
            {t('auth.recoveryWarning')}
          </Alert>
          <Button type="submit" variant="contained" loading={busy}>
            {t('common.continue')}
          </Button>
        </Stack>
      )}
      {stage === 'password' && (
        <Stack component="form" noValidate spacing={2} onSubmit={submitPassword}>
          {failure}
          <NewPasswordFields value={password} label={t('auth.newPassword')} disabled={busy} autoFocus />
          <Button type="submit" variant="contained" loading={busy}>
            {t('common.continue')}
          </Button>
        </Stack>
      )}
      {stage === 'new-key' && prepared && (
        <RecoveryKeyStep
          recoveryKey={prepared.recoveryKey}
          note={t('auth.newKeyReplacesOld')}
          confirmLabel={t('auth.recoverAccount')}
          onConfirmed={() => send(false)}
        />
      )}
      {stage === 'sending' && (
        <Stack spacing={2}>
          {failure ?? <CircularProgress aria-label={t('auth.recoveringAccount')} sx={{ alignSelf: 'center' }} />}
        </Stack>
      )}
      {stage === 'unknown' && (
        <Stack spacing={2}>
          {failure}
          <Typography variant="body2">{t('auth.recoveryUnknown')}</Typography>
          <Button variant="contained" loading={busy} onClick={() => send(true)}>
            {t('auth.checkAgain')}
          </Button>
        </Stack>
      )}
      {stage === 'failed' && (
        <Stack spacing={2}>
          {failure}
          <Typography variant="body2">{t('auth.recoveryFailedAdvice')}</Typography>
          <Button
            variant="contained"
            onClick={() => {
              setError(null)
              setStage('key')
            }}
          >
            {t('auth.startAgain')}
          </Button>
        </Stack>
      )}
    </AuthLayout>
  )
}
