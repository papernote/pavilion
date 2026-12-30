import NewFolderIcon from '@mui/icons-material/CreateNewFolderOutlined'
import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import { type ReactNode, useState } from 'react'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { UnlockSafeDialog } from '@/components/safes/SafeDialogs'
import { describeError } from '@/features/files/errors'
import type { FileItem } from '@/features/files/item'
import { toDisplayName } from '@/features/files/names'
import { createFolder } from '@/features/files/operations'
import { sortItems } from '@/features/files/sort'
import { useNodes } from '@/features/files/useNodes'
import { folderChoices } from '@/features/safes/safeFiles'
import { createFolder as createFolderInSafe } from '@/features/safes/safeIndex'
import { safeSessions, type SafeSummary, useOpenSafe } from '@/features/safes/safeSession'
import { useSafeItems } from '@/features/safes/useSafeItems'
import { useT } from '@/i18n'
import { newId } from '@/services/crypto'
import { FolderBreadcrumbs, type Crumb } from './FolderBreadcrumbs'
import { type FolderChoice, FolderChoices } from './FolderChoices'
import { NameDialog } from './NameDialog'

interface FolderPickerDialogProps {
  title: ReactNode
  submitLabel: string
  /** These folders cannot be opened, so a folder is never moved into itself. */
  excluded: readonly FileItem[]
  /** A target that makes no sense, such as the current folder when moving. */
  isAllowed: (folderId: string | null) => boolean
  onSubmit: (folderId: string | null) => Promise<void>
  /** Offers the vaults of the account next to the folders. */
  onSubmitToSafe?: (safeId: string, folderId: string | null) => Promise<void>
  onClose: () => void
}

export function FolderPickerDialog({ title, submitLabel, excluded, isAllowed, onSubmit, onSubmitToSafe, onClose }: FolderPickerDialogProps) {
  const t = useT()
  const [folderPath, setFolderPath] = useState<Crumb[]>([])
  const [place, setPlace] = useState<{ vault: SafeSummary; folderId: string | null } | null>(null)
  const [busy, setBusy] = useState(false)
  const [naming, setNaming] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const nodeFolderId = folderPath.at(-1)?.id ?? null
  const { state, reload } = useNodes({ type: 'folder', parentId: nodeFolderId })
  const vaults = useSafeItems()
  const safe = useOpenSafe(place?.vault.id ?? '')
  // Also when the vault was locked meanwhile, so that nothing ends up in My Files unnoticed.
  const mustUnlock = place !== null && !safe && !busy

  const inside = safe && folderChoices(safe.tree, place?.folderId ?? null)
  const folderId = inside ? (inside.path.at(-1)?.id ?? null) : nodeFolderId
  const path = safe && inside ? [{ id: safe.id, label: toDisplayName(safe.name) }, ...inside.path] : folderPath
  const listed = [
    ...(state?.items.filter((item) => item.kind === 'folder') ?? []),
    ...(onSubmitToSafe && nodeFolderId === null ? vaults.items.filter((item) => item.readable) : []),
  ]
  const folders: FolderChoice[] = inside
    ? inside.folders
    : sortItems(listed, { key: 'name', direction: 'asc' }).map((item) => ({ id: item.id, label: item.label, isVault: item.safe !== undefined }))
  const isReady = inside !== null || state?.status === 'ready'

  const open = (folder: FolderChoice) => {
    setError(null)
    if (safe) setPlace({ vault: safe, folderId: folder.id })
    else if (folder.isVault) setPlace({ vault: { id: folder.id, name: folder.label }, folderId: null })
    else setFolderPath([...folderPath, { id: folder.id, label: folder.label }])
  }

  const goTo = (id: string | null) => {
    if (safe && id !== null) setPlace({ vault: safe, folderId: id === safe.id ? null : id })
    else {
      setPlace(null)
      setFolderPath(folderPath.slice(0, folderPath.findIndex((crumb) => crumb.id === id) + 1))
    }
  }

  const create = (name: string) =>
    safe ? safeSessions.change(safe.id, createFolderInSafe(newId(), folderId, name)) : createFolder(folderId, name)

  const submit = async () => {
    if (mustUnlock) return
    setBusy(true)
    setError(null)
    try {
      await (safe ? onSubmitToSafe?.(safe.id, folderId) : onSubmit(folderId))
      onClose()
    } catch (cause) {
      setError(describeError(cause))
      setBusy(false)
    }
  }

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title={title}
      maxWidth="sm"
      busy={busy}
      actions={
        <>
          <Button color="inherit" startIcon={<NewFolderIcon />} onClick={() => setNaming(true)} disabled={busy} sx={{ mr: 'auto' }}>
            {t('files.newFolder')}
          </Button>
          <Button variant="contained" onClick={() => void submit()} loading={busy} disabled={!isReady || mustUnlock || (!safe && !isAllowed(folderId))}>
            {submitLabel}
          </Button>
        </>
      }
    >
      <FolderBreadcrumbs path={path} onOpen={goTo} />
      {error && (
        <Alert severity="error" variant="outlined" sx={{ mt: 1 }}>
          {error}
        </Alert>
      )}
      {safe && (
        <Alert severity="warning" variant="outlined" sx={{ mt: 1 }}>
          {t('safes.moveWarning')}
        </Alert>
      )}
      <Box sx={{ minHeight: 280, maxHeight: { md: 360 }, overflowY: 'auto', mt: 1 }}>
        {!inside && state?.status === 'loading' && <ListSkeleton rows={5} label={t('files.loadingFolders')} />}
        {!inside && state?.status === 'error' && <ErrorState description={describeError(state.error)} onRetry={reload} />}
        {isReady && <FolderChoices folders={folders} blocked={new Set(excluded.map((item) => item.id))} disabled={busy} onOpen={open} />}
      </Box>
      {naming && !mustUnlock && (
        <NameDialog title={t('files.newFolder')} submitLabel={t('common.create')} onSubmit={create} onClose={() => setNaming(false)} />
      )}
      {mustUnlock && <UnlockSafeDialog safe={place.vault} onClose={() => !safeSessions.get(place.vault.id) && setPlace(null)} />}
    </ResponsiveDialog>
  )
}
