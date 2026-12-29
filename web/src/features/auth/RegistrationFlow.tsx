import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import CircularProgress from '@mui/material/CircularProgress'
import Link from '@mui/material/Link'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { type SubmitEvent, useEffect, useState } from 'react'
import { Link as RouterLink } from 'react-router'
import { paths } from '@/app/paths'
import { useSession } from '@/app/session'
import { AuthLayout } from '@/components/layout/AuthLayout'
import { useAction } from '@/hooks/useAction'
import { type PlainMessageKey, useT } from '@/i18n'
import type { ApiErrorCode } from '@/services/api/client'
import type { Session } from '@/services/api/types'
import { isNotApplied } from '@/services/auth/errors'
import { withKeyStore } from '@/services/auth/keyStore'
import {
  type Identity,
  type PreparedRegistration,
  prepareRegistration,
  register,
} from '@/services/auth/registration'
import { useHoldUpdates } from '@/services/pwa/updates'
import { useNewPassword } from './newPassword'
import { NewPasswordFields } from './NewPasswordFields'
import { RecoveryKeyStep } from './RecoveryKeyStep'

const USERNAME = /^[a-z0-9._-]{3,32}$/

export interface RegistrationFlowProps {
  mode: 'setup' | 'register'
  invite?: string
  /** Without open registration an invite is required. */
  inviteRequired?: boolean
}

type Stage = 'details' | 'recovery-key' | 'sending' | 'unknown'

const TITLES: Record<Stage, PlainMessageKey> = {
  details: 'auth.createYourAccount',
  'recovery-key': 'auth.saveRecoveryKey',
  sending: 'auth.creatingAccount',
  unknown: 'auth.noAnswer',
}

export function RegistrationFlow({ mode, invite: initialInvite = '', inviteRequired = false }: RegistrationFlowProps) {
  const t = useT()
  const { openSession } = useSession()
  const { busy, error, run } = useAction()
  const [stage, setStage] = useState<Stage>('details')
  const [prepared, setPrepared] = useState<PreparedRegistration | null>(null)
  const [username, setUsername] = useState('')
  const [code, setCode] = useState(initialInvite)
  const [showProblems, setShowProblems] = useState(false)
  const [knowsAccount, setKnowsAccount] = useState(false)
  const password = useNewPassword()
  useHoldUpdates(prepared !== null)

  const isSetup = mode === 'setup'
  useEffect(() => {
    if (!isSetup) return
    // Browsers that refuse to store keys show their own message on the next step.
    withKeyStore((store) => store.knowsAccount()).then(setKnowsAccount, () => undefined)
  }, [isSetup])

  const name = username.trim().toLowerCase()
  const codeMissing = code.trim() === '' && (isSetup || inviteRequired)
  const messages: Partial<Record<ApiErrorCode, string>> = {
    conflict: t('auth.usernameTaken'),
    unauthorized: isSetup ? t('auth.setupTokenWrong') : t('auth.inviteInvalid'),
    forbidden: isSetup ? t('auth.setupTokenWrong') : t('auth.inviteInvalid'),
  }

  const send = (isRetry = false) => {
    if (!prepared) return
    const identity: Identity = {
      username: name,
      ...(code.trim() && (isSetup ? { setup_token: code.trim() } : { invite: code.trim() })),
    }
    setStage('sending')
    void run(async () => {
      let session: Session
      try {
        session = await register(prepared, identity)
      } catch (cause) {
        // A failed check says nothing about the first request, which may even still be running.
        setStage(isRetry || !isNotApplied(cause) ? 'unknown' : 'details')
        throw cause
      }
      await openSession(session)
    }, messages)
  }

  const submitDetails = (event: SubmitEvent) => {
    event.preventDefault()
    setShowProblems(true)
    if (!USERNAME.test(name) || codeMissing) return
    if (prepared) {
      send()
      return
    }
    if (!password.validate()) return
    void run(async () => {
      setPrepared(await prepareRegistration(password.password))
      setStage('recovery-key')
    })
  }

  const failure = error && (
    <Alert severity="error" variant="outlined">
      {error}
    </Alert>
  )

  const signInLink = !isSetup && (stage === 'details' || stage === 'unknown') && (
    <Link component={RouterLink} to={paths.login}>
      {t('auth.haveAccount')}
    </Link>
  )

  return (
    <AuthLayout
      title={t(TITLES[stage])}
      description={stage === 'details' && (isSetup ? t('auth.setupDescription') : t('auth.registerDescription'))}
      footer={signInLink}
    >
      {stage === 'details' && (
        <Stack component="form" noValidate spacing={2} onSubmit={submitDetails}>
          {failure}
          {knowsAccount && (
            <Alert severity="warning" variant="outlined">
              {t('auth.setupKnownAccount')}
            </Alert>
          )}
          {prepared && (
            <Alert severity="info" variant="outlined">
              {t('auth.credentialsKept')}
            </Alert>
          )}
          {(isSetup || inviteRequired || initialInvite) && (
            <TextField
              fullWidth
              required
              autoFocus
              label={isSetup ? t('auth.setupToken') : t('auth.inviteCode')}
              value={code}
              disabled={busy}
              onChange={(event) => setCode(event.target.value)}
              error={showProblems && codeMissing}
              helperText={isSetup ? t('auth.setupTokenHint') : t('auth.inviteCodeHint')}
              slotProps={{ htmlInput: { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } }}
            />
          )}
          <TextField
            fullWidth
            required
            label={t('common.username')}
            value={username}
            disabled={busy}
            onChange={(event) => setUsername(event.target.value)}
            error={showProblems && !USERNAME.test(name)}
            helperText={t('auth.usernameHint')}
            slotProps={{ htmlInput: { autoComplete: 'username', autoCapitalize: 'none', spellCheck: false } }}
          />
          {!prepared && <NewPasswordFields value={password} disabled={busy} />}
          <Button type="submit" variant="contained" loading={busy}>
            {prepared ? t('auth.createAccount') : t('common.continue')}
          </Button>
        </Stack>
      )}
      {stage === 'recovery-key' && prepared && (
        <RecoveryKeyStep
          recoveryKey={prepared.recoveryKey}
          confirmLabel={t('auth.createAccount')}
          onConfirmed={() => send()}
        />
      )}
      {stage === 'sending' && (
        <Stack spacing={2}>
          {failure ?? <CircularProgress aria-label={t('auth.creatingAccount')} sx={{ alignSelf: 'center' }} />}
        </Stack>
      )}
      {stage === 'unknown' && (
        <Stack spacing={2}>
          {failure}
          <Typography variant="body2">{t('auth.registrationUnknown')}</Typography>
          <Button variant="contained" loading={busy} onClick={() => send(true)}>
            {t('auth.checkAgain')}
          </Button>
        </Stack>
      )}
    </AuthLayout>
  )
}
