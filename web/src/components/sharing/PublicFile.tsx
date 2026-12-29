import DownloadIcon from '@mui/icons-material/FileDownloadOutlined'
import FullIcon from '@mui/icons-material/OpenInFullOutlined'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Paper from '@mui/material/Paper'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { PageHeader } from '@/components/common/PageHeader'
import { PreviewDialog } from '@/components/common/PreviewDialog'
import { PreviewContent } from '@/components/preview/PreviewContent'
import { fileType } from '@/features/files/fileType'
import type { ReadableItem } from '@/features/files/item'
import type { RemoteFile } from '@/features/files/remoteFile'
import { previewSupport } from '@/features/preview/loadPreview'
import { describeExpiry } from '@/features/sharing/describeShare'
import { useDirectDownload } from '@/features/sharing/useDirectDownload'
import { useT } from '@/i18n'
import type { Timestamp } from '@/services/api/types'
import { radius } from '@/theme/tokens'
import { cleanText } from '@/utils/foreignText'
import { formatBytes } from '@/utils/formatBytes'
import { DownloadStatus } from './DownloadStatus'
import { SenderDescription } from './SenderDescription'

interface PublicFileProps {
  item: ReadableItem
  file: RemoteFile
  expiresAt: Timestamp | null
}

export function PublicFile({ item, file, expiresAt }: PublicFileProps) {
  const t = useT()
  const { state, start, cancel } = useDirectDownload()
  const [viewing, setViewing] = useState(false)
  const running = state.status === 'running'
  const { description } = item.meta
  const name = cleanText(item.label, 255)

  return (
    <>
      <PageHeader
        title={name}
        documentTitle={t('sharing.sharedFile')}
        description={t('sharing.typeSizeAndExpiry', {
          type: fileType(item).label,
          size: formatBytes(file.size),
          expiry: describeExpiry(expiresAt),
        })}
        actions={
          <>
            {previewSupport(file, 'viewer').kind && (
              <Button variant="outlined" color="inherit" startIcon={<FullIcon />} onClick={() => setViewing(true)}>
                {t('common.open')}
              </Button>
            )}
            <Button variant="contained" startIcon={<DownloadIcon />} disabled={running} onClick={() => void start(file)}>
              {t('common.download')}
            </Button>
          </>
        }
      />
      <Stack spacing={2}>
        <DownloadStatus state={state} onCancel={cancel} />
        <Paper variant="outlined" sx={{ p: 2, borderRadius: `${radius.surface}px` }}>
          <PreviewContent file={file} item={item} size="panel" />
        </Paper>
        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
          {t('sharing.trustWarning')}
        </Typography>
        {description && <SenderDescription>{description}</SenderDescription>}
      </Stack>
      <PreviewDialog open={viewing} onClose={() => setViewing(false)} title={name}>
        <Box sx={{ maxWidth: 1000, mx: 'auto', p: { xs: 2, md: 3 } }}>
          {viewing && <PreviewContent file={file} item={item} size="viewer" />}
        </Box>
      </PreviewDialog>
    </>
  )
}
