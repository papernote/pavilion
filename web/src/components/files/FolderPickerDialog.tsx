import ChevronIcon from '@mui/icons-material/ChevronRightOutlined'
import FolderIcon from '@mui/icons-material/FolderOutlined'
import NewFolderIcon from '@mui/icons-material/CreateNewFolderOutlined'
import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import List from '@mui/material/List'
import ListItemButton from '@mui/material/ListItemButton'
import ListItemIcon from '@mui/material/ListItemIcon'
import ListItemText from '@mui/material/ListItemText'
import Typography from '@mui/material/Typography'
import { type ReactNode, useState } from 'react'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { describeError } from '@/features/files/errors'
import type { FileItem } from '@/features/files/item'
import { createFolder } from '@/features/files/operations'
import { sortItems } from '@/features/files/sort'
import { useNodes } from '@/features/files/useNodes'
import { useT } from '@/i18n'
import { FolderBreadcrumbs, type Crumb } from './FolderBreadcrumbs'
import { NameDialog } from './NameDialog'

interface FolderPickerDialogProps {
  title: ReactNode
  submitLabel: string
  /** These folders cannot be opened, so a folder is never moved into itself. */
  excluded: readonly FileItem[]
  /** A target that makes no sense, such as the current folder when moving. */
  isAllowed: (folderId: string | null) => boolean
  onSubmit: (folderId: string | null) => Promise<void>
  onClose: () => void
}

export function FolderPickerDialog({ title, submitLabel, excluded, isAllowed, onSubmit, onClose }: FolderPickerDialogProps) {
  const t = useT()
  const [path, setPath] = useState<Crumb[]>([])
  const [busy, setBusy] = useState(false)
  const [naming, setNaming] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const folderId = path.at(-1)?.id ?? null
  const { state, reload } = useNodes({ type: 'folder', parentId: folderId })
  const blocked = new Set(excluded.map((item) => item.id))
  const folders = sortItems(state?.items.filter((item) => item.kind === 'folder') ?? [], { key: 'name', direction: 'asc' })

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      await onSubmit(folderId)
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
          <Button variant="contained" onClick={() => void submit()} loading={busy} disabled={!isAllowed(folderId) || state?.status !== 'ready'}>
            {submitLabel}
          </Button>
        </>
      }
    >
      <FolderBreadcrumbs path={path} onOpen={(id) => setPath(path.slice(0, path.findIndex((crumb) => crumb.id === id) + 1))} />
      {error && (
        <Alert severity="error" variant="outlined" sx={{ mt: 1 }}>
          {error}
        </Alert>
      )}
      <Box sx={{ minHeight: 280, maxHeight: { md: 360 }, overflowY: 'auto', mt: 1 }}>
        {state?.status === 'loading' && <ListSkeleton rows={5} label={t('files.loadingFolders')} />}
        {state?.status === 'error' && <ErrorState description={describeError(state.error)} onRetry={reload} />}
        {state?.status === 'ready' && folders.length === 0 && (
          <Typography variant="body2" sx={{ color: 'text.secondary', textAlign: 'center', py: 8 }}>
            {t('files.noFolders')}
          </Typography>
        )}
        <List disablePadding aria-label={t('files.folders')}>
          {folders.map((folder) => (
            <li key={folder.id}>
              <ListItemButton
                disabled={blocked.has(folder.id) || busy}
                onClick={() => setPath([...path, { id: folder.id, label: folder.label }])}
              >
                <ListItemIcon sx={{ minWidth: 36 }}>
                  <FolderIcon />
                </ListItemIcon>
                <ListItemText primary={folder.label} slotProps={{ primary: { variant: 'body2', noWrap: true } }} />
                <ChevronIcon fontSize="small" sx={{ color: 'text.secondary' }} />
              </ListItemButton>
            </li>
          ))}
        </List>
      </Box>
      {naming && (
        <NameDialog
          title={t('files.newFolder')}
          submitLabel={t('common.create')}
          onSubmit={(name) => createFolder(folderId, name)}
          onClose={() => setNaming(false)}
        />
      )}
    </ResponsiveDialog>
  )
}
