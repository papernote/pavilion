import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { QRCodeSVG } from 'qrcode.react'
import { type ReactNode, useState } from 'react'
import { useCurrentUser } from '@/app/session'
import { useNotify } from '@/components/common/notifications'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { SecretDisplay } from '@/components/common/SecretDisplay'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { ListSkeleton } from '@/components/common/Skeletons'
import { TotpField } from '@/components/common/TotpField'
import { useAction } from '@/hooks/useAction'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import { disableTotp, enableTotp, loadTotp, newTotpSecret, TOTP_CODE_LENGTH } from '@/services/auth/totp'
import { CurrentPassword } from './CurrentPassword'

interface DialogProps {
  onClose: () => void
  onChanged: () => void
}

interface TwoFactorDialogProps extends DialogProps {
  title: string
  description: string
  submitLabel: string
  doneText: string
  destructive?: boolean
  /** Whether everything besides the password is filled in. */
  ready?: boolean
  send: (password: string) => Promise<void>
  children?: ReactNode
}

function TwoFactorDialog({
  onClose,
  onChanged,
  title,
  description,
  submitLabel,
  doneText,
  destructive = false,
  ready = true,
  send,
  children,
}: TwoFactorDialogProps) {
  const t = useT()
  const notify = useNotify()
  const [password, setPassword] = useState('')
  const { busy, error, run } = useAction()

  const submit = () =>
    void run(
      async () => {
        await send(password)
        notify(doneText)
        onClose()
      },
      { conflict: t('settings.twoFactorConflict') },
      // Also after a failure, because the answer of an applied change may be lost.
    ).then(onChanged)

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      busy={busy}
      title={title}
      description={description}
      onSubmit={submit}
      actions={
        <>
          <Button color="inherit" disabled={busy} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            type="submit"
            variant="contained"
            color={destructive ? 'error' : 'primary'}
            loading={busy}
            disabled={!password || !ready}
          >
            {submitLabel}
          </Button>
        </>
      }
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        {children}
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
        <CurrentPassword value={password} onChange={setPassword} disabled={busy} autoFocus={destructive} />
      </Stack>
    </ResponsiveDialog>
  )
}

function TurnOnDialog(props: DialogProps) {
  const t = useT()
  const { username } = useCurrentUser()
  const [secret] = useState(() => newTotpSecret(username))
  const [code, setCode] = useState('')
  return (
    <TwoFactorDialog
      {...props}
      title={t('settings.twoFactorTurnOnTitle')}
      description={t('settings.twoFactorScan')}
      submitLabel={t('settings.turnOn')}
      doneText={t('settings.twoFactorTurnedOn')}
      ready={code.length === TOTP_CODE_LENGTH}
      send={(password) => enableTotp(password, secret, code)}
    >
      {/* Scanners need a light background, also in the dark theme. */}
      <Box sx={{ alignSelf: 'center', p: 1.5, borderRadius: 1, bgcolor: '#ffffff', lineHeight: 0 }}>
        <QRCodeSVG value={secret.uri} size={176} title={t('settings.twoFactorQrCode')} />
      </Box>
      <SecretDisplay label={t('settings.twoFactorSecret')} value={secret.text} />
      <Typography variant="body2">{t('settings.twoFactorEnterCode')}</Typography>
      <TotpField value={code} onValueChange={setCode} />
      <Alert severity="info" variant="outlined">
        {t('settings.twoFactorLost')}
      </Alert>
    </TwoFactorDialog>
  )
}

function TurnOffDialog(props: DialogProps) {
  const t = useT()
  return (
    <TwoFactorDialog
      {...props}
      title={t('settings.twoFactorTurnOffTitle')}
      description={t('settings.twoFactorTurnOffText')}
      submitLabel={t('settings.turnOff')}
      doneText={t('settings.twoFactorTurnedOff')}
      destructive
      send={disableTotp}
    />
  )
}

export function TwoFactorCard() {
  const t = useT()
  const { data, error, reload } = useResource(loadTotp)
  const [dialog, setDialog] = useState<'on' | 'off' | null>(null)
  const props = { onClose: () => setDialog(null), onChanged: reload }

  return (
    <SectionCard title={t('settings.twoFactor')} description={t('settings.twoFactorHelp')}>
      {error && !data && (
        <Alert severity="error" variant="outlined">
          {error}
        </Alert>
      )}
      {!data && !error && <ListSkeleton rows={1} />}
      {data && (
        <SettingRow
          label={t('settings.authenticatorApp')}
          description={data.enabled ? t('settings.twoFactorOn') : t('settings.twoFactorOff')}
          control={
            data.enabled ? (
              <Button color="error" aria-label={t('settings.twoFactorTurnOff')} onClick={() => setDialog('off')}>
                {t('settings.turnOff')}
              </Button>
            ) : (
              <Button
                variant="outlined"
                color="inherit"
                aria-label={t('settings.twoFactorTurnOn')}
                onClick={() => setDialog('on')}
              >
                {t('settings.turnOn')}
              </Button>
            )
          }
        />
      )}
      {dialog === 'on' && <TurnOnDialog {...props} />}
      {dialog === 'off' && <TurnOffDialog {...props} />}
    </SectionCard>
  )
}
