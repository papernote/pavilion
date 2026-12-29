import AddIcon from '@mui/icons-material/AddOutlined'
import NewFolderIcon from '@mui/icons-material/CreateNewFolderOutlined'
import UploadFolderIcon from '@mui/icons-material/DriveFolderUploadOutlined'
import UploadIcon from '@mui/icons-material/UploadFileOutlined'
import Button from '@mui/material/Button'
import { type ChangeEvent, useId, useRef, useState } from 'react'
import { type Action, ActionMenu } from '@/components/common/ActionMenu'
import { useNotify } from '@/components/common/notifications'
import { collectFromInput } from '@/features/uploads/collect'
import { uploadQueue } from '@/features/uploads/uploadQueue'
import { describeError } from '@/features/files/errors'
import { useT } from '@/i18n'

interface NewButtonProps {
  folderId: string | null
  onNewFolder: () => void
}

const canPickFolders = 'webkitdirectory' in HTMLInputElement.prototype

export function NewButton({ folderId, onNewFolder }: NewButtonProps) {
  const t = useT()
  const notify = useNotify()
  const menuId = useId()
  const files = useRef<HTMLInputElement>(null)
  const folder = useRef<HTMLInputElement>(null)
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const open = anchor !== null

  const add = (event: ChangeEvent<HTMLInputElement>) => {
    const collected = collectFromInput(event.target.files ?? [])
    // Allows choosing the same file again.
    event.target.value = ''
    uploadQueue.add(collected, folderId).catch((error: unknown) => notify({ message: describeError(error), severity: 'error' }))
  }

  const actions: Action[] = [
    { id: 'folder', label: t('transfers.newFolder'), icon: <NewFolderIcon />, onSelect: onNewFolder },
    { id: 'files', label: t('transfers.uploadFiles'), icon: <UploadIcon />, dividerBefore: true, onSelect: () => files.current?.click() },
    ...(canPickFolders
      ? [{ id: 'directory', label: t('transfers.uploadFolder'), icon: <UploadFolderIcon />, onSelect: () => folder.current?.click() }]
      : []),
  ]
  return (
    <>
      <Button
        variant="contained"
        startIcon={<AddIcon />}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        onClick={(event) => setAnchor(event.currentTarget)}
      >
        {t('transfers.new')}
      </Button>
      <ActionMenu id={menuId} open={open} onClose={() => setAnchor(null)} title={t('transfers.new')} actions={actions} anchorEl={anchor} />
      <input ref={files} type="file" multiple hidden aria-label={t('transfers.filesToUpload')} onChange={add} />
      <input ref={folder} type="file" hidden aria-label={t('transfers.folderToUpload')} onChange={add} {...{ webkitdirectory: '' }} />
    </>
  )
}
