import Alert from '@mui/material/Alert'
import { useCurrentUser } from '@/app/session'
import { ForeignText } from '@/components/common/ForeignText'
import { Trans } from '@/i18n/Trans'
import { formatDateTime } from '@/utils/formatDate'

/** Shown on every page while an administrator has scheduled the deletion of this account. */
export function DeletionNotice() {
  const { deletion } = useCurrentUser()
  if (!deletion) return null
  return (
    <Alert severity="error" variant="outlined" sx={{ mb: 3 }}>
      <Trans
        id="app.accountDeletion"
        values={{ time: <strong>{formatDateTime(deletion.due_at)}</strong>, name: <ForeignText>{deletion.scheduled_by}</ForeignText> }}
      />
    </Alert>
  )
}
