import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { useNewPassword } from '@/features/auth/newPassword'
import { NewPasswordFields } from '@/features/auth/NewPasswordFields'
import { useT } from '@/i18n'
import {
  preparePasswordChange,
  prepareRecoveryKey,
  prepareRotation,
  resolvePasswordChange,
  resolveRecoveryKey,
  resolveRotation,
  sendPasswordChange,
  sendRecoveryKey,
  sendRotation,
} from '@/services/auth/credentials'
import { CredentialDialog } from './CredentialDialog'
import { CurrentPassword } from './CurrentPassword'
import { PasskeysCard } from './PasskeysCard'
import { TwoFactorCard } from './TwoFactorCard'
import { useCredentialChange } from './useCredentialChange'

interface DialogProps {
  onClose: () => void
}

function PasswordDialog({ onClose }: DialogProps) {
  const t = useT()
  const [current, setCurrent] = useState('')
  const next = useNewPassword()
  const change = useCredentialChange({
    prepare: () => preparePasswordChange(current, next.password),
    send: sendPasswordChange,
    resolve: resolvePasswordChange,
  })
  return (
    <CredentialDialog
      onClose={onClose}
      title={t('settings.changePassword')}
      change={change}
      validate={next.validate}
      submitLabel={t('settings.changePassword')}
      form={
        <>
          <Typography variant="body2">{t('settings.changePasswordEffects')}</Typography>
          <CurrentPassword value={current} onChange={setCurrent} disabled={change.busy} />
          <NewPasswordFields value={next} label={t('settings.newPassword')} disabled={change.busy} />
        </>
      }
      sendingText={t('settings.changePasswordSending')}
      unknownText={t('settings.changePasswordUnknown')}
      doneText={t('settings.changePasswordDone')}
    />
  )
}

function RecoveryKeyDialog({ onClose }: DialogProps) {
  const t = useT()
  const [password, setPassword] = useState('')
  const change = useCredentialChange({
    prepare: () => prepareRecoveryKey(password),
    send: sendRecoveryKey,
    resolve: resolveRecoveryKey,
  })
  return (
    <CredentialDialog
      onClose={onClose}
      title={t('settings.replaceRecoveryKey')}
      change={change}
      submitLabel={t('common.continue')}
      form={
        <>
          <Typography variant="body2">{t('settings.replaceRecoveryKeyEffects')}</Typography>
          <Alert severity="warning" variant="outlined">
            {t('settings.replaceRecoveryKeyWarning')}
          </Alert>
          <CurrentPassword value={password} onChange={setPassword} disabled={change.busy} />
        </>
      }
      recoveryNote={t('settings.oldKeyWorksUntilFinish')}
      sendingText={t('settings.replaceRecoveryKeySending')}
      unknownText={t('settings.replaceRecoveryKeyUnknown')}
      doneText={t('settings.replaceRecoveryKeyDone')}
    />
  )
}

function RotationDialog({ onClose }: DialogProps) {
  const t = useT()
  const [password, setPassword] = useState('')
  const change = useCredentialChange({
    prepare: () => prepareRotation(password),
    send: sendRotation,
    resolve: resolveRotation,
  })
  return (
    <CredentialDialog
      onClose={onClose}
      title={t('settings.replaceVaultKey')}
      change={change}
      submitLabel={t('common.continue')}
      destructive
      form={
        <>
          <Typography variant="body2" component="div">
            {t('settings.replaceVaultKeyWhen')}
            <ul>
              <li>{t('settings.replaceVaultKeyEffectDevices')}</li>
              <li>{t('settings.replaceVaultKeyEffectRecoveryKey')}</li>
              <li>{t('settings.replaceVaultKeyEffectPassword')}</li>
            </ul>
          </Typography>
          <Alert severity="info" variant="outlined">
            {t('settings.replaceVaultKeyLimits')}
          </Alert>
          <CurrentPassword value={password} onChange={setPassword} disabled={change.busy} />
        </>
      }
      recoveryNote={t('settings.oldKeyWorksUntilFinish')}
      sendingText={t('settings.replaceVaultKeySending')}
      unknownText={t('settings.replaceVaultKeyUnknown')}
      doneText={t('settings.replaceVaultKeyDone')}
    />
  )
}

type OpenDialog = 'password' | 'recovery' | 'rotation' | null

export function SecuritySection() {
  const t = useT()
  const [dialog, setDialog] = useState<OpenDialog>(null)
  const close = () => setDialog(null)
  const opener = (name: OpenDialog, label: string, ariaLabel: string) => (
    <Button variant="outlined" color="inherit" aria-label={ariaLabel} onClick={() => setDialog(name)}>
      {label}
    </Button>
  )
  return (
    <Stack spacing={3}>
      <SectionCard title={t('settings.passwordAndRecovery')}>
        <SettingRow
          label={t('common.password')}
          description={t('settings.passwordHelp')}
          control={opener('password', t('settings.change'), t('settings.changePassword'))}
        />
        <SettingRow
          label={t('settings.recoveryKey')}
          description={t('settings.recoveryKeyHelp')}
          control={opener('recovery', t('settings.replace'), t('settings.replaceRecoveryKey'))}
        />
      </SectionCard>
      <TwoFactorCard />
      <PasskeysCard />
      <SectionCard title={t('settings.vaultKey')}>
        <SettingRow
          label={t('settings.replaceVaultKey')}
          description={t('settings.vaultKeyHelp')}
          control={opener('rotation', t('settings.replace'), t('settings.replaceVaultKey'))}
        />
      </SectionCard>
      {dialog === 'password' && <PasswordDialog onClose={close} />}
      {dialog === 'recovery' && <RecoveryKeyDialog onClose={close} />}
      {dialog === 'rotation' && <RotationDialog onClose={close} />}
    </Stack>
  )
}
