import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import LinearProgress from '@mui/material/LinearProgress'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { RecoveryKeyStep } from '@/features/auth/RecoveryKeyStep'
import { useT } from '@/i18n'
import { useHoldUpdates } from '@/services/pwa/updates'
import type { CredentialChangeState } from './useCredentialChange'

export interface CredentialDialogProps {
  onClose: () => void
  title: string
  change: CredentialChangeState
  /** Returns whether the form can be sent. */
  validate?: () => boolean
  submitLabel: string
  destructive?: boolean
  form: ReactNode
  recoveryNote?: ReactNode
  sendingText: string
  unknownText: string
  doneText: string
}

export function CredentialDialog({
  onClose,
  title,
  change,
  validate = () => true,
  submitLabel,
  destructive = false,
  form,
  recoveryNote,
  sendingText,
  unknownText,
  doneText,
}: CredentialDialogProps) {
  const t = useT()
  const { stage, busy, error, progress, recoveryKey } = change
  useHoldUpdates(busy || stage === 'recovery-key' || stage === 'unknown')

  const actions = {
    form: (
      <>
        <Button color="inherit" disabled={busy} onClick={onClose}>
          {t('common.cancel')}
        </Button>
        <Button type="submit" variant="contained" color={destructive ? 'error' : 'primary'} loading={busy}>
          {submitLabel}
        </Button>
      </>
    ),
    'recovery-key': undefined,
    sending: undefined,
    unknown: (
      <Button variant="contained" loading={busy} onClick={change.retry}>
        {t('settings.checkAgain')}
      </Button>
    ),
    done: (
      <Button variant="contained" onClick={onClose}>
        {t('common.done')}
      </Button>
    ),
  }[stage]

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title={title}
      busy={busy}
      actions={actions}
      {...(stage === 'form' && {
        onSubmit: () => {
          if (validate()) change.start()
        },
      })}
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
        {stage === 'form' && recoveryKey && (
          <Alert severity="info" variant="outlined">
            {t('settings.recoveryKeyNotActivated')}
          </Alert>
        )}
        {stage === 'form' && form}
        {stage === 'recovery-key' && recoveryKey && (
          <RecoveryKeyStep
            recoveryKey={recoveryKey}
            note={recoveryNote}
            confirmLabel={t('settings.finish')}
            onConfirmed={change.confirm}
          />
        )}
        {stage === 'sending' && (
          <>
            <Typography variant="body2" role="status">
              {sendingText}
            </Typography>
            <LinearProgress
              aria-label={sendingText}
              {...(progress !== null && { variant: 'determinate' as const, value: progress })}
            />
          </>
        )}
        {stage === 'unknown' && <Typography variant="body2">{unknownText}</Typography>}
        {stage === 'done' && (
          <Alert severity="success" variant="outlined">
            {doneText}
          </Alert>
        )}
      </Stack>
    </ResponsiveDialog>
  )
}
