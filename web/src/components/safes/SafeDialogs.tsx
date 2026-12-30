import Alert from '@mui/material/Alert'
import Checkbox from '@mui/material/Checkbox'
import FormControlLabel from '@mui/material/FormControlLabel'
import TextField from '@mui/material/TextField'
import { useState } from 'react'
import { PasswordField } from '@/components/common/PasswordField'
import { useNotify } from '@/components/common/notifications'
import { NewPasswordFields } from '@/features/auth/NewPasswordFields'
import { useNewPassword } from '@/features/auth/newPassword'
import { nameProblem, toDisplayName } from '@/features/files/names'
import { safeSessions, type SafeSummary, useOpenSafe } from '@/features/safes/safeSession'
import { useT } from '@/i18n'
import { SafeFormDialog } from './SafeFormDialog'

export function NewSafeDialog({ onCreated, onClose }: { onCreated: (id: string) => void; onClose: () => void }) {
  const t = useT()
  const password = useNewPassword()
  const [name, setName] = useState(() => t('safes.vault'))
  const [problem, setProblem] = useState<string | null>(null)
  const [understood, setUnderstood] = useState(false)

  const validate = () => {
    const found = nameProblem(name.trim())
    setProblem(found)
    return password.validate() && !found
  }

  return (
    <SafeFormDialog
      title={t('safes.newVault')}
      description={t('safes.newVaultHint')}
      submitLabel={t('common.create')}
      submitDisabled={!understood}
      validate={validate}
      onSubmit={async () => onCreated(await safeSessions.create(name.trim(), password.password))}
      onClose={onClose}
    >
      {(busy) => (
        <>
          <TextField
            label={t('files.name')}
            value={name}
            onChange={(event) => setName(event.target.value)}
            error={problem !== null}
            helperText={problem}
            disabled={busy}
            autoFocus
            fullWidth
            slotProps={{ htmlInput: { autoComplete: 'off', spellCheck: false } }}
          />
          <NewPasswordFields value={password} label={t('safes.password')} disabled={busy} />
          <Alert severity="warning" variant="outlined">
            {t('safes.noRecovery')}
          </Alert>
          <FormControlLabel
            control={<Checkbox checked={understood} onChange={(event) => setUnderstood(event.target.checked)} />}
            label={t('safes.understood')}
            disabled={busy}
          />
        </>
      )}
    </SafeFormDialog>
  )
}

interface UnlockSafeDialogProps {
  safe: SafeSummary
  onUnlocked?: () => void
  onClose: () => void
}

export function UnlockSafeDialog({ safe: { id, name }, onUnlocked, onClose }: UnlockSafeDialogProps) {
  const t = useT()
  const [password, setPassword] = useState('')
  return (
    <SafeFormDialog
      title={t('safes.unlockNamed', { name: toDisplayName(name ?? '') })}
      description={t(safeSessions.isClosing(id) ? 'safes.finishingTransfers' : 'safes.unlockHint')}
      submitLabel={t('safes.unlock')}
      submitDisabled={password === ''}
      onSubmit={async () => {
        await safeSessions.unlock(id, password)
        onUnlocked?.()
      }}
      onClose={onClose}
    >
      {(busy) => (
        <PasswordField
          label={t('safes.password')}
          autoComplete="current-password"
          autoFocus
          value={password}
          onValueChange={setPassword}
          disabled={busy}
        />
      )}
    </SafeFormDialog>
  )
}

interface SafeDialogProps {
  safeId: string
  onClose: () => void
}

export function SafePasswordDialog({ safeId, onClose }: SafeDialogProps) {
  const t = useT()
  const notify = useNotify()
  const next = useNewPassword()
  const [current, setCurrent] = useState('')
  return (
    <SafeFormDialog
      title={t('safes.changePassword')}
      submitLabel={t('safes.changePassword')}
      validate={() => next.validate() && current !== ''}
      onSubmit={async () => {
        await safeSessions.changePassword(safeId, current, next.password)
        notify(t('safes.passwordChanged'))
      }}
      onClose={onClose}
    >
      {(busy) => (
        <>
          <PasswordField
            label={t('safes.currentPassword')}
            autoComplete="current-password"
            autoFocus
            value={current}
            onValueChange={setCurrent}
            disabled={busy}
          />
          <NewPasswordFields value={next} label={t('safes.newPassword')} disabled={busy} />
          <Alert severity="warning" variant="outlined">
            {t('safes.noRecovery')}
          </Alert>
        </>
      )}
    </SafeFormDialog>
  )
}

interface DeleteSafeDialogProps {
  safe: SafeSummary
  onDeleted: () => void
  onClose: () => void
}

/** A locked vault also needs its name, because nobody can check first what is in it. */
export function DeleteSafeDialog({ safe: { id, name }, onDeleted, onClose }: DeleteSafeDialogProps) {
  const t = useT()
  const [password, setPassword] = useState('')
  const [typed, setTyped] = useState('')
  // Deleting an open vault closes it, which must not ask for the name any more.
  const [isConfirmedOpen, setIsConfirmedOpen] = useState(false)
  const isLocked = useOpenSafe(id) === null
  const label = name === null ? null : toDisplayName(name)
  const needsName = isLocked && !isConfirmedOpen && label !== null
  const isConfirmed = !needsName || typed.trim().normalize('NFC') === label.trim().normalize('NFC')
  return (
    <SafeFormDialog
      title={t('safes.deleteVault')}
      description={t('safes.deleteVaultWarning')}
      submitLabel={t('safes.deleteVault')}
      destructive
      submitDisabled={password === '' || !isConfirmed}
      onSubmit={async () => {
        setIsConfirmedOpen(!isLocked)
        try {
          await safeSessions.delete(id, password)
        } catch (error) {
          setIsConfirmedOpen(false)
          throw error
        }
        onDeleted()
      }}
      onClose={onClose}
    >
      {(busy) => (
        <>
          {needsName && (
            <>
              <Alert severity="warning" variant="outlined" sx={{ overflowWrap: 'anywhere' }}>
                {t('safes.deleteLocked', { name: label })}
              </Alert>
              <TextField
                label={t('safes.vaultName')}
                value={typed}
                onChange={(event) => setTyped(event.target.value)}
                disabled={busy}
                autoFocus
                fullWidth
                slotProps={{ htmlInput: { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } }}
              />
            </>
          )}
          <PasswordField
            label={t('safes.accountPassword')}
            autoComplete="current-password"
            autoFocus={!needsName}
            value={password}
            onValueChange={setPassword}
            disabled={busy}
          />
        </>
      )}
    </SafeFormDialog>
  )
}
