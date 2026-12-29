import DownloadIcon from '@mui/icons-material/FileDownloadOutlined'
import Box from '@mui/material/Box'
import IconButton from '@mui/material/IconButton'
import Link from '@mui/material/Link'
import Tooltip from '@mui/material/Tooltip'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { PreviewDialog } from '@/components/common/PreviewDialog'
import { FileIcon } from '@/components/files/FileIcon'
import { type Crumb, FolderBreadcrumbs } from '@/components/files/FolderBreadcrumbs'
import { ZipDownloadIcon } from '@/components/files/ZipDownloadIcon'
import { PreviewContent } from '@/components/preview/PreviewContent'
import type { Downloadable } from '@/features/downloads/targets'
import { childrenOf, sharedArchive, type SharedEntry } from '@/features/sharing/sharedItems'
import { useT } from '@/i18n'
import { cleanText } from '@/utils/foreignText'
import { formatBytes } from '@/utils/formatBytes'
import { formatDate } from '@/utils/formatDate'
import { ShareRow, ShareRows } from './ShareRow'

interface SharedBrowserProps {
  /** Everything in the share, at any depth. */
  entries: readonly SharedEntry[]
  onDownload: (source: Downloadable) => void
}

/** Lets a recipient walk through shared folders, preview files and download them. */
export function SharedBrowser({ entries, onDownload }: SharedBrowserProps) {
  const t = useT()
  const [path, setPath] = useState<readonly Crumb[]>([])
  const [viewing, setViewing] = useState<SharedEntry | null>(null)
  const shown = childrenOf(entries, path.at(-1)?.id ?? null)

  const open = (entry: SharedEntry) => {
    const { item } = entry
    if (item.kind === 'folder') setPath([...path, { id: item.id, label: cleanText(item.label, 255) }])
    else setViewing(entry)
  }

  return (
    <>
      {path.length > 0 && (
        <FolderBreadcrumbs
          rootLabel={t('sharing.shared')}
          path={path}
          onOpen={(id) => setPath(path.slice(0, path.findIndex((crumb) => crumb.id === id) + 1))}
        />
      )}
      {shown.length === 0 && (
        <Typography variant="body2" sx={{ color: 'text.secondary', mt: 2 }}>
          {t('sharing.folderEmpty')}
        </Typography>
      )}
      <ShareRows label={t('sharing.sharedItems')}>
        {shown.map((entry) => {
          const { item, file } = entry
          const name = cleanText(item.label, 255)
          const isFolder = item.kind === 'folder'
          return (
            <ShareRow
              key={item.id}
              icon={<FileIcon item={item} size={28} />}
              title={
                item.readable ? (
                  <Link
                    component="button"
                    type="button"
                    color="inherit"
                    onClick={() => open(entry)}
                    sx={{ font: 'inherit', textAlign: 'left', overflowWrap: 'anywhere', minHeight: { xs: 44, md: 0 } }}
                  >
                    <ForeignText maxLength={255}>{item.label}</ForeignText>
                  </Link>
                ) : (
                  item.label
                )
              }
              details={
                item.readable &&
                (file
                  ? t('sharing.sizeAndDate', { size: formatBytes(file.size), date: formatDate(item.modified) })
                  : t('sharing.folder'))
              }
              actions={
                item.readable && (
                  <Tooltip title={t(isFolder ? 'sharing.downloadAsZip' : 'common.download')}>
                    <IconButton
                      aria-label={t('sharing.downloadItem', { name })}
                      onClick={() => onDownload(file ?? sharedArchive(entries, [entry]))}
                    >
                      {isFolder ? <ZipDownloadIcon /> : <DownloadIcon />}
                    </IconButton>
                  </Tooltip>
                )
              }
            />
          )
        })}
      </ShareRows>
      {viewing && <SharedPreview entry={viewing} onDownload={onDownload} onClose={() => setViewing(null)} />}
    </>
  )
}

interface SharedPreviewProps {
  entry: SharedEntry
  onDownload: (source: Downloadable) => void
  onClose: () => void
}

export function SharedPreview({ entry: { item, file }, onDownload, onClose }: SharedPreviewProps) {
  const t = useT()
  if (!item.readable || !file) return null
  return (
    <PreviewDialog
      open
      onClose={onClose}
      title={cleanText(item.label, 255)}
      actions={
        <Tooltip title={t('common.download')}>
          <IconButton aria-label={t('common.download')} onClick={() => onDownload(file)}>
            <DownloadIcon />
          </IconButton>
        </Tooltip>
      }
    >
      <Box sx={{ maxWidth: 1000, mx: 'auto', p: { xs: 2, md: 3 } }}>
        <PreviewContent file={file} item={item} size="viewer" />
      </Box>
    </PreviewDialog>
  )
}
