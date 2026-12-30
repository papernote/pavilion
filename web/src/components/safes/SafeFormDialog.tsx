import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import { type ReactNode, useState } from 'react'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { describeSafeError } from '@/features/safes/errors'
import { useT } from '@/i18n'

interface SafeFormDialogProps {
  title: string
  description?: ReactNode
  submitLabel: string
  destructive?: boolean
  submitDisabled?: boolean
  /** Returns whether the form can be sent. */
  validate?: () => boolean
  onSubmit: () => Promise<void>
  onClose: () => void
  children: (busy: boolean) => ReactNode
}

/** A form that stays open with an error message until its work has succeeded. */
export function SafeFormDialog({
  title,
  description,
  submitLabel,
  destructive = false,
  submitDisabled = false,
  validate,
  onSubmit,
  onClose,
  children,
}: SafeFormDialogProps) {
  const t = useT()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async () => {
    if (submitDisabled || (validate && !validate())) return
    setBusy(true)
    setError(null)
    try {
      await onSubmit()
      onClose()
    } catch (cause) {
      setError(describeSafeError(cause))
      setBusy(false)
    }
  }

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title={title}
      description={description}
      busy={busy}
      onSubmit={() => void submit()}
      actions={
        <>
          <Button color="inherit" onClick={onClose} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="contained" color={destructive ? 'error' : 'primary'} loading={busy} disabled={submitDisabled}>
            {submitLabel}
          </Button>
        </>
      }
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
        {children(busy)}
      </Stack>
    </ResponsiveDialog>
  )
}
