import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { useCallback, useState } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { ListSkeleton } from '@/components/common/Skeletons'
import { CurrentPassword } from '@/features/settings/CurrentPassword'
import { useAction } from '@/hooks/useAction'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { AccountLoss, AdminUser, ScheduleDeletionRequest } from '@/services/api/types'
import { confirmPassword, postCredentials } from '@/services/auth/credentials'
import { formatBytes } from '@/utils/formatBytes'

/** The server decides; this is only for the text. */
const DELAY_DAYS = 14

interface DeletionDialogProps {
  user: AdminUser
  onClose: () => void
  onScheduled: () => void
}

export function DeletionDialog({ user, onClose, onScheduled }: DeletionDialogProps) {
  const t = useT()
  const path = `/admin/users/${user.id}/deletion`
  const load = useCallback((signal: AbortSignal) => api.get<AccountLoss>(path, { signal }), [path])
  const { data: loss, error: loadError } = useResource(load)
  const { busy, error, run } = useAction()
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')

  const submit = () =>
    void run(
      async () => {
        const body: ScheduleDeletionRequest = { current_auth_key: await confirmPassword(password), username: name.trim() }
        await postCredentials(path, body)
        onScheduled()
        onClose()
      },
      {
        conflict: t('admin.deletionConflict'),
        quota_exceeded: t('admin.deletionLimit'),
        bad_request: t('admin.deletionNameWrong'),
      },
    )

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      busy={busy}
      onSubmit={submit}
      title={<Trans id="admin.deletionTitle" values={{ name: <ForeignText>{user.username}</ForeignText> }} />}
      description={t('admin.deletionText', { count: DELAY_DAYS })}
      actions={
        <>
          <Button color="inherit" onClick={onClose} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button
            type="submit"
            variant="contained"
            color="error"
            loading={busy}
            disabled={!loss || !password || name.trim().toLowerCase() !== user.username}
          >
            {t('admin.scheduleDeletion')}
          </Button>
        </>
      }
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        {!loss && !loadError && <ListSkeleton rows={1} />}
        {loss && (
          <Alert severity="error" variant="outlined">
            {t('admin.deletionLoss', { files: loss.files, folders: loss.folders, vaults: loss.vaults, size: formatBytes(loss.used_bytes) })}
          </Alert>
        )}
        {(error ?? loadError) && (
          <Alert severity="error" variant="outlined">
            {error ?? loadError}
          </Alert>
        )}
        <Typography variant="body2">
          <Trans id="admin.deletionTypeName" values={{ name: <strong><ForeignText>{user.username}</ForeignText></strong> }} />
        </Typography>
        <TextField
          autoFocus
          fullWidth
          label={t('common.username')}
          value={name}
          disabled={busy}
          onChange={(event) => setName(event.target.value)}
          slotProps={{ htmlInput: { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } }}
        />
        <CurrentPassword value={password} onChange={setPassword} disabled={busy} autoFocus={false} />
      </Stack>
    </ResponsiveDialog>
  )
}
