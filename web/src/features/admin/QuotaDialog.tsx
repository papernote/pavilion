import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import TextField from '@mui/material/TextField'
import { useState } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { AdminUser } from '@/services/api/types'
import { formatBytes } from '@/utils/formatBytes'
import { parseGigabytes, toGigabytes } from './sizes'

interface QuotaDialogProps {
  user: AdminUser
  onClose: () => void
  onSaved: () => void
}

export function QuotaDialog({ user, onClose, onSaved }: QuotaDialogProps) {
  const t = useT()
  const { busy, error, run } = useAction()
  const initial = toGigabytes(user.quota_bytes)
  const [text, setText] = useState(initial)
  const quota = parseGigabytes(text)

  const save = () => {
    if (quota === null) return
    if (text === initial) {
      onClose()
      return
    }
    void run(async () => {
      await api.patch(`/admin/users/${user.id}`, { quota_bytes: quota })
      onSaved()
      onClose()
    })
  }

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      busy={busy}
      onSubmit={save}
      title={<Trans id="admin.storageLimitTitle" values={{ name: <ForeignText>{user.username}</ForeignText> }} />}
      description={t('admin.storageLimitHelp', { used: formatBytes(user.used_bytes) })}
      actions={
        <>
          <Button color="inherit" onClick={onClose} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="contained" loading={busy}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <TextField
        autoFocus
        fullWidth
        sx={{ mt: 1 }}
        label={t('admin.limitInGb')}
        value={text}
        onChange={(event) => setText(event.target.value)}
        error={quota === null}
        helperText={quota === null ? t('admin.limitInvalid') : t('admin.limitEmptyHelp')}
        slotProps={{ htmlInput: { inputMode: 'decimal' } }}
      />
      {error && (
        <Alert severity="error" variant="outlined" sx={{ mt: 2 }}>
          {error}
        </Alert>
      )}
    </ResponsiveDialog>
  )
}
