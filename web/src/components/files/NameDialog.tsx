import Button from '@mui/material/Button'
import TextField from '@mui/material/TextField'
import { type FocusEvent, useState } from 'react'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { describeError } from '@/features/files/errors'
import { nameProblem, splitName } from '@/features/files/names'
import { useT } from '@/i18n'

interface NameDialogProps {
  title: string
  submitLabel: string
  initialName?: string
  /** Selects only the part before the extension. */
  isFile?: boolean
  onSubmit: (name: string) => Promise<unknown>
  onClose: () => void
}

/** Mount it only while it is open, so every use starts with a fresh name. */
export function NameDialog({ title, submitLabel, initialName = '', isFile = false, onSubmit, onClose }: NameDialogProps) {
  const t = useT()
  const [name, setName] = useState(initialName)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    const wanted = name.trim()
    if (initialName && wanted === initialName) {
      onClose()
      return
    }
    const problem = nameProblem(wanted)
    setError(problem)
    if (problem) return
    setBusy(true)
    try {
      await onSubmit(wanted)
      onClose()
    } catch (cause) {
      setError(describeError(cause))
      setBusy(false)
    }
  }

  const selectStem = (event: FocusEvent<HTMLInputElement>) => {
    const { value } = event.target
    event.target.setSelectionRange(0, isFile ? splitName(value).stem.length : value.length)
  }

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title={title}
      busy={busy}
      onSubmit={() => void submit()}
      actions={
        <>
          <Button color="inherit" onClick={onClose} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="contained" loading={busy}>
            {submitLabel}
          </Button>
        </>
      }
    >
      <TextField
        label={t('files.name')}
        value={name}
        onChange={(event) => {
          setName(event.target.value)
          setError(null)
        }}
        onFocus={selectStem}
        error={error !== null}
        helperText={error}
        autoFocus
        fullWidth
        margin="dense"
        slotProps={{ htmlInput: { autoComplete: 'off', spellCheck: false } }}
      />
    </ResponsiveDialog>
  )
}
