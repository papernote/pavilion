import Box from '@mui/material/Box'
import { FolderBreadcrumbs } from '@/components/files/FolderBreadcrumbs'
import { FolderChoices } from '@/components/files/FolderChoices'
import { toDisplayName } from '@/features/files/names'
import { folderChoices } from '@/features/safes/safeFiles'
import type { OpenSafe } from '@/features/safes/safeSession'

interface SafeFolderPickerProps {
  safe: OpenSafe
  folderId: string | null
  onChange: (folderId: string | null) => void
  /** These folders cannot be opened, so a folder is never moved into itself. */
  blocked: ReadonlySet<string>
  disabled: boolean
}

export function SafeFolderPicker({ safe, folderId, onChange, blocked, disabled }: SafeFolderPickerProps) {
  const { path, folders } = folderChoices(safe.tree, folderId)
  return (
    <>
      <FolderBreadcrumbs rootLabel={toDisplayName(safe.name)} path={path} onOpen={onChange} />
      <Box sx={{ minHeight: 240, maxHeight: { md: 320 }, overflowY: 'auto', mt: 1 }}>
        <FolderChoices folders={folders} blocked={blocked} disabled={disabled} onOpen={({ id }) => onChange(id)} />
      </Box>
    </>
  )
}
