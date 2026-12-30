import ChevronIcon from '@mui/icons-material/ChevronRightOutlined'
import FolderIcon from '@mui/icons-material/FolderOutlined'
import VaultIcon from '@mui/icons-material/LockOutlined'
import List from '@mui/material/List'
import ListItemButton from '@mui/material/ListItemButton'
import ListItemIcon from '@mui/material/ListItemIcon'
import ListItemText from '@mui/material/ListItemText'
import Typography from '@mui/material/Typography'
import { useT } from '@/i18n'
import type { Crumb } from './FolderBreadcrumbs'

export interface FolderChoice extends Crumb {
  isVault?: boolean
}

interface FolderChoicesProps {
  folders: readonly FolderChoice[]
  /** These folders cannot be opened. */
  blocked: ReadonlySet<string>
  disabled: boolean
  onOpen: (folder: FolderChoice) => void
}

/** The folders inside the current one, for dialogs that ask for a target. */
export function FolderChoices({ folders, blocked, disabled, onOpen }: FolderChoicesProps) {
  const t = useT()
  if (folders.length === 0) {
    return (
      <Typography variant="body2" sx={{ color: 'text.secondary', textAlign: 'center', py: 8 }}>
        {t('files.noFolders')}
      </Typography>
    )
  }
  return (
    <List disablePadding aria-label={t('files.folders')}>
      {folders.map((folder) => (
        <li key={folder.id}>
          <ListItemButton disabled={blocked.has(folder.id) || disabled} onClick={() => onOpen(folder)}>
            <ListItemIcon sx={{ minWidth: 36 }}>{folder.isVault ? <VaultIcon titleAccess={t('safes.vault')} /> : <FolderIcon />}</ListItemIcon>
            <ListItemText primary={folder.label} slotProps={{ primary: { variant: 'body2', noWrap: true } }} />
            <ChevronIcon fontSize="small" sx={{ color: 'text.secondary' }} />
          </ListItemButton>
        </li>
      ))}
    </List>
  )
}
