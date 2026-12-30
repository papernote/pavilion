import DeleteIcon from '@mui/icons-material/DeleteForeverOutlined'
import RenameIcon from '@mui/icons-material/DriveFileRenameOutlineOutlined'
import LockIcon from '@mui/icons-material/LockOutlined'
import OpenIcon from '@mui/icons-material/OpenInFullOutlined'
import PasswordIcon from '@mui/icons-material/PasswordOutlined'
import { type ReactNode, useState } from 'react'
import { useNavigate } from 'react-router'
import { paths } from '@/app/paths'
import { useSession } from '@/app/session'
import type { Action } from '@/components/common/ActionMenu'
import { useNotify } from '@/components/common/notifications'
import { NameDialog } from '@/components/files/NameDialog'
import { DeleteSafeDialog, SafePasswordDialog, UnlockSafeDialog } from '@/components/safes/SafeDialogs'
import { useT } from '@/i18n'
import { safeSessions, type SafeSummary } from './safeSession'

interface OpenDialog {
  type: 'unlock' | 'rename' | 'password' | 'delete'
  safe: SafeSummary
}

export interface VaultActions {
  /** Asks for the password in a dialog if the vault is locked. */
  open: (safe: SafeSummary) => void
  actionsFor: (safe: SafeSummary) => Action[]
  startRename: (safe: SafeSummary) => void
  startDelete: (safe: SafeSummary) => void
  dialogs: ReactNode
}

export function useVaultActions(): VaultActions {
  const t = useT()
  const notify = useNotify()
  const navigate = useNavigate()
  const { refresh } = useSession()
  const [dialog, setDialog] = useState<OpenDialog | null>(null)
  const close = () => setDialog(null)
  const show = (type: OpenDialog['type']) => (safe: SafeSummary) => setDialog({ type, safe })
  const enter = ({ id }: SafeSummary) => void navigate(`${paths.vault}/${id}`)

  const open = (safe: SafeSummary) => {
    // The page explains what is wrong with an unreadable vault.
    if (safeSessions.get(safe.id) || safe.name === null) enter(safe)
    else show('unlock')(safe)
  }
  const startRename = (safe: SafeSummary) => {
    if (safe.name !== null) show('rename')(safe)
  }
  const startDelete = show('delete')

  const remove = (safe: SafeSummary): Action => ({
    id: 'delete',
    label: t('safes.deleteVault'),
    icon: <DeleteIcon />,
    destructive: true,
    dividerBefore: true,
    onSelect: () => startDelete(safe),
  })

  const manage = (safe: SafeSummary): Action[] => {
    if (safe.name === null) return [remove(safe)]
    return [
      { id: 'rename', label: t('safes.rename'), icon: <RenameIcon />, onSelect: () => startRename(safe) },
      { id: 'password', label: t('safes.changePassword'), icon: <PasswordIcon />, onSelect: () => show('password')(safe) },
      remove(safe),
    ]
  }

  const actionsFor = (safe: SafeSummary): Action[] => [
    { id: 'open', label: t('common.open'), icon: <OpenIcon />, onSelect: () => open(safe) },
    ...(safeSessions.get(safe.id)
      ? [{ id: 'lock', label: t('safes.lockNow'), icon: <LockIcon />, onSelect: () => safeSessions.lock(safe.id) }]
      : []),
    ...manage(safe),
  ]

  const renderDialog = ({ type, safe }: OpenDialog) => {
    switch (type) {
      case 'unlock':
        return <UnlockSafeDialog safe={safe} onUnlocked={() => enter(safe)} onClose={close} />
      case 'rename':
        return (
          <NameDialog
            title={t('safes.rename')}
            submitLabel={t('files.rename')}
            initialName={safe.name ?? ''}
            onSubmit={(name) => safeSessions.rename(safe.id, name)}
            onClose={close}
          />
        )
      case 'password':
        return <SafePasswordDialog safeId={safe.id} onClose={close} />
      case 'delete':
        return (
          <DeleteSafeDialog
            safe={safe}
            onDeleted={() => {
              void refresh().catch(() => undefined)
              notify(t('safes.vaultDeleted'))
            }}
            onClose={close}
          />
        )
    }
  }

  return { open, actionsFor, startRename, startDelete, dialogs: dialog && renderDialog(dialog) }
}
