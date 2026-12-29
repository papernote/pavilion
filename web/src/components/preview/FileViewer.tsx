import Box from '@mui/material/Box'
import { type Action, ActionMenuButton } from '@/components/common/ActionMenu'
import { PreviewDialog } from '@/components/common/PreviewDialog'
import type { ReadableItem } from '@/features/files/item'
import { remoteFile } from '@/features/files/remoteFile'
import { useT } from '@/i18n'
import { PreviewContent } from './PreviewContent'

interface FileViewerProps {
  item: ReadableItem | null
  actions: Action[]
  onClose: () => void
}

export function FileViewer({ item, actions, onClose }: FileViewerProps) {
  const t = useT()
  const file = item && remoteFile(item)
  return (
    <PreviewDialog
      open={file !== null}
      onClose={onClose}
      title={item?.label ?? ''}
      actions={item && <ActionMenuButton label={t('common.actionsFor', { name: item.label })} title={item.label} actions={actions} />}
    >
      <Box
        sx={{
          maxWidth: 960,
          mx: 'auto',
          minHeight: '100%',
          p: { xs: 1, md: 3 },
          display: 'grid',
          alignContent: 'safe center',
          gridTemplateColumns: 'minmax(0, 1fr)',
        }}
      >
        {file && <PreviewContent key={item.id} file={file} item={item} size="viewer" />}
      </Box>
    </PreviewDialog>
  )
}
