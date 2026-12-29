import PasskeyIcon from '@mui/icons-material/FingerprintOutlined'
import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Divider from '@mui/material/Divider'
import Link from '@mui/material/Link'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import { type SubmitEvent, useState } from 'react'
import { Link as RouterLink } from 'react-router'
import { paths } from '@/app/paths'
import { useSession } from '@/app/session'
import { PasswordField } from '@/components/common/PasswordField'
import { TotpField } from '@/components/common/TotpField'
import { AuthLayout } from '@/components/layout/AuthLayout'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'
import { ApiError } from '@/services/api/client'
import { passkeysSupported, signInWithPasskey } from '@/services/auth/passkeys'
import { signInWithPassword } from '@/services/auth/registration'
import { TOTP_CODE_LENGTH } from '@/services/auth/totp'

export function Component() {
  const t = useT()
  const { state, openSession } = useSession()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [needsCode, setNeedsCode] = useState(false)
  const [method, setMethod] = useState<'password' | 'passkey'>('password')
  const { busy, error, setError, run } = useAction()

  const signIn = (totpCode?: string) => {
    setMethod('password')
    void run(
      async () => {
        try {
          const { session, password: keys } = await signInWithPassword(username.trim().toLowerCase(), password, totpCode)
          await openSession(session, keys)
        } catch (cause) {
          setCode('')
          if (!(cause instanceof ApiError && cause.code === 'totp_required')) throw cause
          setNeedsCode(true)
        }
      },
      { unauthorized: t('auth.signInRejected') },
    )
  }

  const submit = (event: SubmitEvent) => {
    event.preventDefault()
    if (!username.trim() || !password) setError(t('auth.signInDetailsMissing'))
    else signIn()
  }

  const submitCode = (event: SubmitEvent) => {
    event.preventDefault()
    signIn(code)
  }

  const goBack = () => {
    setNeedsCode(false)
    setPassword('')
    setCode('')
    setError(null)
  }

  const usePasskey = () => {
    setMethod('passkey')
    void run(async () => openSession(await signInWithPasskey()), {
      unauthorized: t('auth.passkeyNotRegistered'),
      forbidden: t('auth.noPasskeysHere'),
    })
  }

  if (needsCode) {
    return (
      <AuthLayout
        title={t('auth.enterCode')}
        description={t('auth.enterCodeDescription')}
        footer={
          <Link component={RouterLink} to={paths.recovery}>
            {t('auth.lostAuthenticator')}
          </Link>
        }
      >
        <Stack component="form" noValidate spacing={2} onSubmit={submitCode}>
          {error && (
            <Alert severity="error" variant="outlined">
              {error}
            </Alert>
          )}
          <TotpField autoFocus value={code} disabled={busy} onValueChange={setCode} />
          <Button type="submit" variant="contained" loading={busy} disabled={code.length !== TOTP_CODE_LENGTH}>
            {t('auth.signIn')}
          </Button>
          <Button color="inherit" disabled={busy} onClick={goBack}>
            {t('common.back')}
          </Button>
        </Stack>
      </AuthLayout>
    )
  }

  const ended = state.status === 'unauthenticated' && state.ended
  return (
    <AuthLayout
      title={t('auth.signIn')}
      footer={
        <Stack
          direction="row"
          spacing={2}
          // Stands on the baseline and is as high as a capital letter.
          divider={<Divider orientation="vertical" sx={{ height: 10, borderColor: 'text.disabled', opacity: 0.4 }} />}
          sx={{ alignItems: 'baseline', justifyContent: 'center', whiteSpace: 'nowrap' }}
        >
          <Link component={RouterLink} to={paths.recovery}>
            {t('auth.useRecoveryKey')}
          </Link>
          <Link component={RouterLink} to={paths.register}>
            {t('auth.createAnAccount')}
          </Link>
        </Stack>
      }
    >
      <Stack spacing={2}>
        {ended && !error && (
          <Alert severity="info" variant="outlined">
            {t('auth.sessionEnded')}
          </Alert>
        )}
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
        <Stack component="form" noValidate spacing={2} onSubmit={submit}>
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
          <PasswordField
            label={t('common.password')}
            autoComplete="current-password"
            value={password}
            disabled={busy}
            onValueChange={setPassword}
          />
          <Button type="submit" variant="contained" loading={busy && method === 'password'} disabled={busy}>
            {t('auth.signIn')}
          </Button>
        </Stack>
        {passkeysSupported() && (
          <>
            <Divider>{t('auth.or')}</Divider>
            <Button
              variant="outlined"
              color="inherit"
              startIcon={<PasskeyIcon />}
              loading={busy && method === 'passkey'}
              disabled={busy}
              onClick={usePasskey}
            >
              {t('auth.signInWithPasskey')}
            </Button>
          </>
        )}
      </Stack>
    </AuthLayout>
  )
}
