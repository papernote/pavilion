import DownloadIcon from '@mui/icons-material/FileDownloadOutlined'
import InfoIcon from '@mui/icons-material/InfoOutlined'
import SharedIcon from '@mui/icons-material/PeopleOutlined'
import RemoveIcon from '@mui/icons-material/PlaylistRemoveOutlined'
import ProblemIcon from '@mui/icons-material/ReportGmailerrorredOutlined'
import Box from '@mui/material/Box'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import { useCallback, useState } from 'react'
import { ActionMenuButton } from '@/components/common/ActionMenu'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { useNotify } from '@/components/common/notifications'
import { PreviewDialog } from '@/components/common/PreviewDialog'
import { ListSkeleton } from '@/components/common/Skeletons'
import { EmptyState, ErrorState } from '@/components/common/StateMessage'
import { UserAvatar } from '@/components/common/UserAvatar'
import { FileIcon } from '@/components/files/FileIcon'
import { ZipDownloadIcon } from '@/components/files/ZipDownloadIcon'
import { downloadQueue } from '@/features/downloads/downloadQueue'
import type { Downloadable } from '@/features/downloads/targets'
import { describeError, UserError } from '@/features/files/errors'
import { type IncomingEntry, type IncomingProblem, loadIncomingShares, loadSharedItems } from '@/features/sharing/incomingShares'
import { childrenOf, describeNames, sharedArchive } from '@/features/sharing/sharedItems'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useResource } from '@/hooks/useResource'
import { useRetained } from '@/hooks/useRetained'
import { type PlainMessageKey, type Translate, useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import { useVault } from '@/services/vault/session'
import { iconSize } from '@/theme/tokens'
import { explained } from '@/utils/explained'
import { cleanText } from '@/utils/foreignText'
import { formatBytes } from '@/utils/formatBytes'
import { IncomingDetails } from './IncomingDetails'
import { SharedBrowser, SharedPreview } from './SharedBrowser'
import { ShareTable, ShareTableRow } from './ShareTable'

const PROBLEMS: Record<IncomingProblem, PlainMessageKey> = {
  'not-authentic': 'sharing.notAuthentic',
  unsupported: 'sharing.newerVersion',
  damaged: 'sharing.damaged',
}

const rootsOf = ({ opened }: IncomingEntry) => (typeof opened === 'string' ? [] : childrenOf(opened, null))

const nameOf = (t: Translate, entry: IncomingEntry) =>
  typeof entry.opened === 'string' ? t('sharing.unreadableShare') : describeNames(rootsOf(entry).map(({ item }) => cleanText(item.label, 255)))

/** The only item of the share, if it is a file; everything else opens as a list. */
function singleFile(entry: IncomingEntry) {
  const [first, ...others] = rootsOf(entry)
  return others.length === 0 && first?.file ? { ...first, file: first.file } : null
}

function SharedFolder({ entry, onDownload, onClose }: { entry: IncomingEntry; onDownload: (source: Downloadable) => void; onClose: () => void }) {
  const t = useT()
  const vault = useVault()
  const load = useCallback((signal: AbortSignal) => loadSharedItems(vault, entry.share, signal), [vault, entry])
  const { data, error, reload } = useResource(load)
  return (
    <PreviewDialog open onClose={onClose} title={nameOf(t, entry)}>
      <Box sx={{ maxWidth: 1000, mx: 'auto', p: { xs: 2, md: 3 } }}>
        {error ? (
          <ErrorState title={t('sharing.shareNotLoaded')} description={error} onRetry={reload} />
        ) : !data ? (
          <ListSkeleton label={t('sharing.loadingItems')} />
        ) : typeof data === 'string' ? (
          <ErrorState title={t('sharing.shareNotOpened')} description={t(PROBLEMS[data])} onRetry={reload} />
        ) : (
          <SharedBrowser entries={data} onDownload={onDownload} />
        )}
      </Box>
    </PreviewDialog>
  )
}

export function IncomingList() {
  const t = useT()
  const vault = useVault()
  const notify = useNotify()
  const isMobile = useIsMobile()
  const load = useCallback((signal: AbortSignal) => loadIncomingShares(vault, signal), [vault])
  const { data, error, reload } = useResource(load)
  const [viewing, setViewing] = useState<IncomingEntry | null>(null)
  const [details, setDetails] = useState<IncomingEntry | null>(null)
  const [removing, setRemoving] = useState<IncomingEntry | null>(null)
  const shown = useRetained(removing)
  const viewedFile = viewing && singleFile(viewing)

  const download = (source: Downloadable | Promise<Downloadable>) => {
    Promise.resolve(source)
      .then((ready) => downloadQueue.startFile(ready))
      .catch((cause: unknown) => notify({ message: describeError(cause), severity: 'error' }))
  }

  const packAll = async (entry: IncomingEntry) => {
    const entries = await loadSharedItems(vault, entry.share)
    if (typeof entries === 'string') throw new UserError(t(PROBLEMS[entries]))
    return sharedArchive(entries, childrenOf(entries, null))
  }

  if (error) return <ErrorState title={t('sharing.sharesNotLoaded')} description={error} onRetry={reload} />
  if (!data) return <ListSkeleton label={t('sharing.loadingShares')} />
  if (data.length === 0) {
    return (
      <EmptyState
        icon={SharedIcon}
        title={t('sharing.nothingSharedWithMe')}
        description={t('sharing.nothingSharedWithMeHint')}
      />
    )
  }

  const renderEntry = (entry: IncomingEntry) => {
    const { share, opened } = entry
    const readable = typeof opened !== 'string'
    const single = singleFile(entry)
    const [root] = rootsOf(entry)
    const name = nameOf(t, entry)
    const startDownload = () => download(single ? single.file : packAll(entry))
    const downloadLabel = t(single ? 'common.download' : 'sharing.downloadAsZip')
    const downloadIcon = single ? <DownloadIcon /> : <ZipDownloadIcon />
    return (
      <ShareTableRow
        key={share.id}
        icon={root ? <FileIcon item={root.item} size={26} /> : <ProblemIcon aria-hidden color="error" />}
        name={name}
        {...(readable && { onOpen: () => setViewing(entry) })}
        person={{
          avatar: <UserAvatar name={share.owner.username} size={iconSize.medium} />,
          name: <ForeignText>{share.owner.username}</ForeignText>,
        }}
        amount={single ? formatBytes(single.file.size) : t('sharing.fileCount', { count: share.file_count })}
        sharedAt={share.created_at}
        expiresAt={share.expires_at}
        summary="amount"
        problem={readable ? undefined : t(PROBLEMS[opened])}
        actions={
          <>
            {readable && !isMobile && (
              <Tooltip title={downloadLabel}>
                <IconButton aria-label={t('sharing.downloadItem', { name })} onClick={startDownload}>
                  {downloadIcon}
                </IconButton>
              </Tooltip>
            )}
            <ActionMenuButton
              label={t('common.actionsFor', { name })}
              title={name}
              actions={[
                ...(readable && isMobile ? [{ id: 'download', label: downloadLabel, icon: downloadIcon, onSelect: startDownload }] : []),
                { id: 'details', label: t('sharing.detailsAndSender'), icon: <InfoIcon />, onSelect: () => setDetails(entry) },
                { id: 'remove', label: t('sharing.removeFromList'), icon: <RemoveIcon />, destructive: true, onSelect: () => setRemoving(entry) },
              ]}
            />
          </>
        }
      />
    )
  }

  return (
    <>
      <ShareTable label={t('sharing.sharedWithMe')} personLabel={t('sharing.senderColumn')} narrowNote={t('sharing.sendersUnverified')}>
        {data.map(renderEntry)}
      </ShareTable>
      {viewing &&
        (viewedFile ? (
          <SharedPreview entry={viewedFile} onDownload={download} onClose={() => setViewing(null)} />
        ) : (
          <SharedFolder entry={viewing} onDownload={download} onClose={() => setViewing(null)} />
        ))}
      {details && <IncomingDetails entry={details} name={nameOf(t, details)} onClose={() => setDetails(null)} />}
      <ConfirmDialog
        open={removing !== null}
        title={
          shown && (
            <Trans id="sharing.removeQuestion" values={{ name: <ForeignText maxLength={255}>{nameOf(t, shown)}</ForeignText> }} />
          )
        }
        description={
          shown ? t('sharing.removeHint', { owner: cleanText(shown.share.owner.username) }) : t('sharing.removeHintUnknown')
        }
        confirmLabel={t('common.remove')}
        destructive
        onConfirm={async () => {
          if (!removing) return
          await explained(api.delete(`/shares/${removing.share.id}`))
          reload()
        }}
        onClose={() => setRemoving(null)}
      />
    </>
  )
}
