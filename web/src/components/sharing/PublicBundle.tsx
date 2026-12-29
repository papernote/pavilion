import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { PageHeader } from '@/components/common/PageHeader'
import { ZipDownloadIcon } from '@/components/files/ZipDownloadIcon'
import { describeExpiry } from '@/features/sharing/describeShare'
import { childrenOf, sharedArchive, type SharedEntry } from '@/features/sharing/sharedItems'
import { useDirectDownload } from '@/features/sharing/useDirectDownload'
import { useT } from '@/i18n'
import type { Timestamp } from '@/services/api/types'
import { cleanText } from '@/utils/foreignText'
import { formatBytes } from '@/utils/formatBytes'
import { DownloadStatus } from './DownloadStatus'
import { SharedBrowser } from './SharedBrowser'

/** The page of a public link to a folder or to several items. */
export function PublicBundle({ entries, expiresAt }: { entries: readonly SharedEntry[]; expiresAt: Timestamp | null }) {
  const t = useT()
  const { state, start, cancel } = useDirectDownload()
  const roots = childrenOf(entries, null)
  const files = entries.flatMap(({ file }) => file ?? [])
  const size = files.reduce((sum, file) => sum + file.size, 0)
  const [only] = roots.length === 1 ? roots : []
  return (
    <>
      <PageHeader
        title={only ? cleanText(only.item.label, 255) : t('sharing.sharedItemCount', { count: roots.length })}
        documentTitle={t('sharing.sharedFiles')}
        description={t('sharing.filesSizeAndExpiry', {
          count: files.length,
          size: formatBytes(size),
          expiry: describeExpiry(expiresAt),
        })}
        actions={
          <Button
            variant="contained"
            startIcon={<ZipDownloadIcon />}
            disabled={state.status === 'running' || files.length === 0}
            onClick={() => void start(sharedArchive(entries, roots))}
          >
            {t('sharing.downloadAll')}
          </Button>
        }
      />
      <Stack spacing={2}>
        <DownloadStatus state={state} onCancel={cancel} />
        <div>
          <SharedBrowser entries={entries} onDownload={(source) => void start(source)} />
        </div>
        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
          {t('sharing.trustWarning')}
        </Typography>
      </Stack>
    </>
  )
}
