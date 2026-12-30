import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import { useState } from 'react'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import type { FileItem } from '@/features/files/item'
import { describeSafeError } from '@/features/safes/errors'
import { moveEntries, withoutInner } from '@/features/safes/safeIndex'
import { type OpenSafe, safeSessions } from '@/features/safes/safeSession'
import { useT } from '@/i18n'
import { SafeFolderPicker } from './SafeFolderPicker'

interface MoveInSafeDialogProps {
  safe: OpenSafe
  items: readonly FileItem[]
  /** The folder that is shown first. */
  startId: string | null
  onClose: () => void
}

export function MoveInSafeDialog({ safe, items, startId, onClose }: MoveInSafeDialogProps) {
  const t = useT()
  const [folderId, setFolderId] = useState(startId)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const ids = items.map(({ id }) => id)

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      await safeSessions.change(safe.id, moveEntries(withoutInner(safe.tree, ids), folderId))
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
      title={t('files.moveItems', { count: items.length })}
      maxWidth="sm"
      busy={busy}
      actions={
        <Button variant="contained" loading={busy} disabled={items.every((item) => item.parentId === folderId)} onClick={() => void submit()}>
          {t('files.moveHere')}
        </Button>
      }
    >
      {error && (
        <Alert severity="error" variant="outlined" sx={{ mb: 1 }}>
          {error}
        </Alert>
      )}
      <SafeFolderPicker safe={safe} folderId={folderId} onChange={setFolderId} blocked={new Set(ids)} disabled={busy} />
    </ResponsiveDialog>
  )
}
