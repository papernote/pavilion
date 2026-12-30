import { FolderPickerDialog } from '@/components/files/FolderPickerDialog'
import { collectFromInput } from '@/features/uploads/collect'
import { clearSharedFiles, useSharedFiles } from '@/features/uploads/sharedFiles'
import { uploadQueue } from '@/features/uploads/uploadQueue'
import { useT } from '@/i18n'

/** Always asks first, because any website can send files to the address of the share target. */
export function SharedFilesDialog() {
  const t = useT()
  const files = useSharedFiles()
  if (files.length === 0) return null
  return (
    <FolderPickerDialog
      title={t('transfers.saveShared', { count: files.length })}
      submitLabel={t('transfers.uploadHere')}
      excluded={[]}
      isAllowed={() => true}
      onSubmit={(folderId) => uploadQueue.add(collectFromInput(files), folderId)}
      onClose={clearSharedFiles}
    />
  )
}
