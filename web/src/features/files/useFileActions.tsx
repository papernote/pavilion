import CopyIcon from '@mui/icons-material/ContentCopyOutlined'
import DeleteIcon from '@mui/icons-material/DeleteForeverOutlined'
import TrashIcon from '@mui/icons-material/DeleteOutlined'
import MoveIcon from '@mui/icons-material/DriveFileMoveOutlined'
import RenameIcon from '@mui/icons-material/DriveFileRenameOutlineOutlined'
import DownloadIcon from '@mui/icons-material/FileDownloadOutlined'
import InfoIcon from '@mui/icons-material/InfoOutlined'
import OpenIcon from '@mui/icons-material/OpenInFullOutlined'
import RestoreIcon from '@mui/icons-material/RestoreOutlined'
import StarredIcon from '@mui/icons-material/StarBorderOutlined'
import UnstarIcon from '@mui/icons-material/StarRounded'
import { type ReactNode, useState } from 'react'
import { useSession } from '@/app/session'
import type { Action } from '@/components/common/ActionMenu'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { useNotify } from '@/components/common/notifications'
import { FolderPickerDialog } from '@/components/files/FolderPickerDialog'
import { NameDialog } from '@/components/files/NameDialog'
import { ZipDownloadIcon } from '@/components/files/ZipDownloadIcon'
import { downloadQueue } from '@/features/downloads/downloadQueue'
import { canSaveFolders } from '@/features/downloads/targets'
import { moveToSafe } from '@/features/safes/moveToSafe'
import { t as translate, useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { cleanText } from '@/utils/foreignText'
import { useFileActionExtensions } from './actionExtensions'
import { describeError, UserError } from './errors'
import { type FileItem, isReadable, type ReadableItem } from './item'
import { nodeStore } from './nodeStore'
import {
  type BatchResult,
  copyAll,
  createFolder,
  deleteAll,
  emptyTrash,
  moveAll,
  rename,
  restoreAll,
  starAll,
  trashAll,
} from './operations'

type OpenDialog =
  | { type: 'create'; parentId: string | null }
  | { type: 'rename'; item: ReadableItem }
  | { type: 'move' | 'copy' | 'delete'; items: readonly FileItem[] }
  | { type: 'empty'; before: number }

export interface FileActionsOptions {
  isTrash: boolean
  onOpen: (item: FileItem) => void
  onDetails: (item: FileItem) => void
}

export interface FileActions {
  actionsFor: (items: readonly FileItem[]) => Action[]
  /** Renames the item if exactly one readable item is given. */
  startRename: (items: readonly FileItem[]) => void
  /** Moves to the trash, or deletes permanently inside the trash. */
  startDelete: (items: readonly FileItem[]) => void
  startCreate: (parentId: string | null) => void
  startEmptyTrash: () => void
  dialogs: ReactNode
}

/** A single item is shown by its name, several by their number. */
const messages = {
  moveTitle: { named: 'files.moveNamed', counted: 'files.moveItems' },
  copyTitle: { named: 'files.copyNamed', counted: 'files.copyItems' },
  deleteTitle: { named: 'files.deleteNamed', counted: 'files.deleteItems' },
  restored: { named: 'files.restoredNamed', counted: 'files.restoredItems' },
  trashed: { named: 'files.trashedNamed', counted: 'files.trashedItems' },
  moved: { named: 'files.movedNamed', counted: 'files.movedItems' },
  copied: { named: 'files.copiedNamed', counted: 'files.copiedItems' },
  deleted: { named: 'files.deletedNamed', counted: 'files.deletedItems' },
} as const

type FailureKey =
  | 'files.restoreFailed' | 'files.trashFailed' | 'files.starFailed' | 'files.moveFailed' | 'files.copyFailed'
  | 'files.deleteFailed'

function successText(message: keyof typeof messages, items: readonly FileItem[]): string {
  const { named, counted } = messages[message]
  if (items.length !== 1) return translate(counted, { count: items.length })
  return translate(named, { name: cleanText(items[0]?.label ?? '') })
}

function titleFor(message: keyof typeof messages, items: readonly FileItem[]): ReactNode {
  const { named, counted } = messages[message]
  if (items.length !== 1) return translate(counted, { count: items.length })
  return <Trans id={named} values={{ name: <ForeignText maxLength={255}>{items[0]?.label ?? ''}</ForeignText> }} />
}

function failureText({ failed, done }: BatchResult, message: FailureKey): string {
  const total = failed.length + done.length
  const reason = describeError(failed[0]?.error)
  return total === 1 ? reason : translate(message, { failed: failed.length, count: total, reason })
}

/** Dialogs show the message of the error they receive, which has to be written for the user. */
const forDialog = async (work: () => Promise<void>) => {
  try {
    await work()
  } catch (error) {
    throw new UserError(describeError(error))
  }
}

export function useFileActions({ isTrash, onOpen, onDetails }: FileActionsOptions): FileActions {
  const t = useT()
  const notify = useNotify()
  const { refresh } = useSession()
  const extensions = useFileActionExtensions()
  const [dialog, setDialog] = useState<OpenDialog | null>(null)
  const close = () => setDialog(null)

  const report = (result: BatchResult, failure: FailureKey, message: string, undo?: () => void) => {
    if (result.failed.length > 0) notify({ message: failureText(result, failure), severity: 'error' })
    else if (result.done.length > 0) {
      const renamed = result.renamed > 0 ? ` ${t('files.namesNumbered')}` : ''
      notify({ message: `${message}${renamed}`, ...(undo && { action: { label: t('files.undo'), onSelect: undo } }) })
    }
  }

  const run = (work: () => Promise<void>) => {
    work().catch((error: unknown) => notify({ message: describeError(error), severity: 'error' }))
  }

  const restore = (items: readonly FileItem[]) =>
    run(async () => report(await restoreAll(items), 'files.restoreFailed', successText('restored', items)))

  const trash = (items: readonly FileItem[]) =>
    run(async () => {
      const result = await trashAll(items)
      report(result, 'files.trashFailed', successText('trashed', items), () => restore(result.done))
    })

  const star = (items: readonly FileItem[], starred: boolean) =>
    run(async () => {
      const result = await starAll(items, starred)
      if (result.failed.length > 0) report(result, 'files.starFailed', '')
    })

  const download = (items: readonly FileItem[], asZip = false) =>
    run(async () => {
      const skipped = await (asZip ? downloadQueue.startZip(items) : downloadQueue.start(items))
      if (skipped > 0) notify({ message: t('files.unreadableLeftOut', { count: skipped }), severity: 'info' })
    })

  const move = async (items: readonly FileItem[], folderId: string | null) =>
    report(await moveAll(items, folderId), 'files.moveFailed', successText('moved', items))

  const reportMoveToSafe = (kept: number) =>
    notify(kept > 0 ? { message: translate('safes.moveKept', { count: kept }), severity: 'info' } : translate('safes.moveDone'))

  const copy = async (items: readonly FileItem[], folderId: string | null) => {
    const result = await copyAll(items, folderId)
    if (result.skipped === 0) {
      report(result, 'files.copyFailed', successText('copied', items))
      return
    }
    const failed = result.failed.length > 0 ? `${failureText(result, 'files.copyFailed')} ` : ''
    notify({ message: `${failed}${t('files.copyIncomplete', { count: result.skipped })}`, severity: 'error' })
  }

  const deleteForever = (items: readonly FileItem[]) =>
    forDialog(async () => {
      const result = await deleteAll(items)
      void refresh().catch(() => undefined)
      report(result, 'files.deleteFailed', successText('deleted', items))
    })

  const actionsFor = (items: readonly FileItem[]): Action[] => {
    const [single] = items
    if (!single) return []
    const isSingle = items.length === 1
    const readable = items.every(isReadable)
    const details: Action = { id: 'details', label: t('files.details'), icon: <InfoIcon />, onSelect: () => onDetails(single) }

    if (isTrash) {
      return [
        { id: 'restore', label: t('files.restore'), icon: <RestoreIcon />, onSelect: () => restore(items) },
        ...(isSingle ? [details] : []),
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

    const allStarred = items.every((item) => item.node.starred)
    const hasFolder = items.some((item) => item.kind === 'folder')
    const canOpen = isSingle && (single.kind === 'folder' || single.readable)
    return [
      ...(canOpen ? [{ id: 'open', label: t('common.open'), icon: <OpenIcon />, onSelect: () => onOpen(single) }] : []),
      ...(items.some(isReadable) && (!hasFolder || canSaveFolders())
        ? [{ id: 'download', label: t('common.download'), icon: <DownloadIcon />, onSelect: () => download(items) }]
        : []),
      ...(items.some(isReadable) && (hasFolder || !isSingle)
        ? [{ id: 'download-zip', label: t('files.downloadAsZip'), icon: <ZipDownloadIcon />, onSelect: () => download(items, true) }]
        : []),
      ...extensions
        .filter((extension) => extension.isAvailable(items))
        .map(({ id, label, icon, onSelect }) => ({ id, label, icon, onSelect: () => onSelect(items) })),
      {
        id: 'star',
        label: allStarred ? t('files.removeStar') : t('files.addStar'),
        icon: allStarred ? <UnstarIcon /> : <StarredIcon />,
        onSelect: () => star(items, !allStarred),
      },
      ...(isSingle && single.readable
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
      ...(readable ? [{ id: 'copy', label: t('common.copy'), icon: <CopyIcon />, onSelect: () => setDialog({ type: 'copy', items }) }] : []),
      ...(isSingle ? [details] : []),
      {
        id: 'trash',
        label: t('files.moveToTrash'),
        icon: <TrashIcon />,
        destructive: true,
        dividerBefore: true,
        onSelect: () => trash(items),
      },
    ]
  }

  const startRename = (items: readonly FileItem[]) => {
    const [item] = items
    if (items.length === 1 && item?.readable && !isTrash) setDialog({ type: 'rename', item })
  }

  const startDelete = (items: readonly FileItem[]) => {
    if (items.length === 0) return
    if (isTrash) setDialog({ type: 'delete', items })
    else trash(items)
  }

  const startEmptyTrash = () => {
    const { items } = nodeStore.getState({ type: 'view', view: 'trash' })
    const before = items.reduce((newest, { node }) => Math.max(newest, node.trashed_at ?? 0), 0)
    if (before > 0) setDialog({ type: 'empty', before })
  }

  const renderDialog = (open: OpenDialog) => {
    switch (open.type) {
      case 'create':
        return (
          <NameDialog
            title={t('files.newFolder')}
            submitLabel={t('common.create')}
            onSubmit={(name) => createFolder(open.parentId, name)}
            onClose={close}
          />
        )
      case 'rename':
        return (
          <NameDialog
            title={open.item.kind === 'folder' ? t('files.renameFolder') : t('files.renameFile')}
            submitLabel={t('files.rename')}
            initialName={open.item.meta.name}
            isFile={open.item.kind === 'file'}
            onSubmit={(name) => rename(open.item, name)}
            onClose={close}
          />
        )
      case 'move':
        return (
          <FolderPickerDialog
            title={titleFor('moveTitle', open.items)}
            submitLabel={t('files.moveHere')}
            excluded={open.items}
            isAllowed={(folderId) => open.items.some((item) => item.parentId !== folderId)}
            onSubmit={(folderId) => move(open.items, folderId)}
            onSubmitToSafe={(safeId, folderId) => moveToSafe(open.items, safeId, folderId, reportMoveToSafe)}
            onClose={close}
          />
        )
      case 'copy':
        return (
          <FolderPickerDialog
            title={titleFor('copyTitle', open.items)}
            submitLabel={t('files.copyHere')}
            excluded={[]}
            isAllowed={() => true}
            onSubmit={(folderId) => copy(open.items, folderId)}
            onClose={close}
          />
        )
      case 'delete':
        return (
          <ConfirmDialog
            open
            title={titleFor('deleteTitle', open.items)}
            description={t('files.deleteWarning')}
            confirmLabel={t('common.delete')}
            destructive
            onConfirm={() => deleteForever(open.items)}
            onClose={close}
          />
        )
      case 'empty':
        return (
          <ConfirmDialog
            open
            title={t('files.emptyTrashQuestion')}
            description={t('files.emptyTrashWarning')}
            confirmLabel={t('files.emptyTrash')}
            destructive
            onConfirm={() =>
              forDialog(async () => {
                await emptyTrash(open.before)
                void refresh().catch(() => undefined)
              })
            }
            onClose={close}
          />
        )
    }
  }

  return {
    actionsFor,
    startRename,
    startDelete,
    startCreate: (parentId) => setDialog({ type: 'create', parentId }),
    startEmptyTrash,
    dialogs: dialog && renderDialog(dialog),
  }
}
