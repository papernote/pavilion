import DeleteIcon from '@mui/icons-material/DeleteForeverOutlined'
import MoveIcon from '@mui/icons-material/DriveFileMoveOutlined'
import RenameIcon from '@mui/icons-material/DriveFileRenameOutlineOutlined'
import DownloadIcon from '@mui/icons-material/FileDownloadOutlined'
import InfoIcon from '@mui/icons-material/InfoOutlined'
import OpenIcon from '@mui/icons-material/OpenInFullOutlined'
import { type ReactNode, useState } from 'react'
import { useSession } from '@/app/session'
import type { Action } from '@/components/common/ActionMenu'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { useNotify } from '@/components/common/notifications'
import { NameDialog } from '@/components/files/NameDialog'
import { ZipDownloadIcon } from '@/components/files/ZipDownloadIcon'
import { MoveInSafeDialog } from '@/components/safes/MoveInSafeDialog'
import { downloadQueue } from '@/features/downloads/downloadQueue'
import { describeError, UserError } from '@/features/files/errors'
import type { FileItem } from '@/features/files/item'
import { useT } from '@/i18n'
import { newId } from '@/services/crypto'
import { toTrees } from './safeFiles'
import { createFolder, removeEntries, renameEntry, withoutInner } from './safeIndex'
import { type OpenSafe, safeSessions } from './safeSession'

type OpenDialog =
  | { type: 'create' }
  | { type: 'rename'; item: FileItem }
  | { type: 'move' | 'delete'; items: readonly FileItem[] }

export interface SafeActionsOptions {
  safe: OpenSafe
  folderId: string | null
  onOpen: (item: FileItem) => void
  onDetails: (item: FileItem) => void
}

/** What can be done with files and folders inside an open vault. */
export interface SafeActions {
  actionsFor: (items: readonly FileItem[]) => Action[]
  startCreate: () => void
  /** Renames the item if exactly one is given. */
  startRename: (items: readonly FileItem[]) => void
  startDelete: (items: readonly FileItem[]) => void
  dialogs: ReactNode
}

export function useSafeActions({ safe, folderId, onOpen, onDetails }: SafeActionsOptions): SafeActions {
  const t = useT()
  const notify = useNotify()
  const { refresh } = useSession()
  const [dialog, setDialog] = useState<OpenDialog | null>(null)
  const { id: safeId, tree } = safe
  const close = () => setDialog(null)

  const download = (items: readonly FileItem[], asZip: boolean) => {
    const start = () =>
      asZip
        ? downloadQueue.startZipOf(toTrees(safeId, tree, withoutInner(tree, items.map(({ id }) => id))), safeId)
        : downloadQueue.start(items)
    start().catch((error: unknown) => notify({ message: describeError(error), severity: 'error' }))
  }

  const remove = async (items: readonly FileItem[]) => {
    try {
      await safeSessions.change(safeId, removeEntries(items.map(({ id }) => id)))
    } catch (error) {
      // The dialog shows the message as it is.
      throw new UserError(describeError(error))
    }
    void refresh().catch(() => undefined)
    notify(t('safes.deleted', { count: items.length }))
  }

  const actionsFor = (items: readonly FileItem[]): Action[] => {
    const [single] = items
    if (!single) return []
    const isSingle = items.length === 1
    const hasFolder = items.some((item) => item.kind === 'folder')
    return [
      ...(isSingle ? [{ id: 'open', label: t('common.open'), icon: <OpenIcon />, onSelect: () => onOpen(single) }] : []),
      ...(hasFolder ? [] : [{ id: 'download', label: t('common.download'), icon: <DownloadIcon />, onSelect: () => download(items, false) }]),
      ...(hasFolder || !isSingle
        ? [{ id: 'download-zip', label: t('files.downloadAsZip'), icon: <ZipDownloadIcon />, onSelect: () => download(items, true) }]
        : []),
      ...(isSingle
        ? [
            {
              id: 'rename',
              label: t('files.rename'),
              icon: <RenameIcon />,
              dividerBefore: true,
              onSelect: () => setDialog({ type: 'rename', item: single }),
            },
          ]
        : []),
      { id: 'move', label: t('files.move'), icon: <MoveIcon />, onSelect: () => setDialog({ type: 'move', items }) },
      ...(isSingle ? [{ id: 'details', label: t('files.details'), icon: <InfoIcon />, onSelect: () => onDetails(single) }] : []),
      {
        id: 'delete',
        label: t('files.deletePermanently'),
        icon: <DeleteIcon />,
        destructive: true,
        dividerBefore: true,
        onSelect: () => setDialog({ type: 'delete', items }),
      },
    ]
  }

  const renderDialog = (open: OpenDialog) => {
    switch (open.type) {
      case 'create':
        return (
          <NameDialog
            title={t('files.newFolder')}
            submitLabel={t('common.create')}
            onSubmit={(name) => safeSessions.change(safeId, createFolder(newId(), folderId, name))}
            onClose={close}
          />
        )
      case 'rename':
        return (
          <NameDialog
            title={open.item.kind === 'folder' ? t('files.renameFolder') : t('files.renameFile')}
            submitLabel={t('files.rename')}
            initialName={tree.get(open.item.id)?.name ?? open.item.label}
            isFile={open.item.kind === 'file'}
            onSubmit={(name) => safeSessions.change(safeId, renameEntry(open.item.id, name))}
            onClose={close}
          />
        )
      case 'move':
        return <MoveInSafeDialog safe={safe} items={open.items} startId={folderId} onClose={close} />
      case 'delete':
        return (
          <ConfirmDialog
            open
            title={t('files.deleteItems', { count: open.items.length })}
            description={t('safes.deleteWarning')}
            confirmLabel={t('common.delete')}
            destructive
            onConfirm={() => remove(open.items)}
            onClose={close}
          />
        )
    }
  }

  return {
    actionsFor,
    startCreate: () => setDialog({ type: 'create' }),
    startRename: (items) => {
      const [item] = items
      if (item && items.length === 1) setDialog({ type: 'rename', item })
    },
    startDelete: (items) => {
      if (items.length > 0) setDialog({ type: 'delete', items })
    },
    dialogs: dialog && renderDialog(dialog),
  }
}
