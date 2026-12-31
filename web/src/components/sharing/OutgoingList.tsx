import LinkIcon from '@mui/icons-material/LinkOutlined'
import RevokeLinkIcon from '@mui/icons-material/LinkOffOutlined'
import SharedIcon from '@mui/icons-material/PeopleOutlined'
import DeletedUserIcon from '@mui/icons-material/PersonOffOutlined'
import RevokePersonIcon from '@mui/icons-material/PersonRemoveOutlined'
import Alert from '@mui/material/Alert'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import { useMemo, useState } from 'react'
import { ListSkeleton } from '@/components/common/Skeletons'
import { EmptyState, ErrorState } from '@/components/common/StateMessage'
import { UserAvatar } from '@/components/common/UserAvatar'
import { CategoryIcon, FileIcon } from '@/components/files/FileIcon'
import type { FileItem } from '@/features/files/item'
import { useNodes } from '@/features/files/useNodes'
import { loadShares } from '@/features/sharing/createShare'
import { describeUpdates, shareTarget } from '@/features/sharing/describeShare'
import { describeNames } from '@/features/sharing/sharedItems'
import { useShareUpdates } from '@/features/sharing/shareUpdates'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import type { Share } from '@/services/api/types'
import { iconSize } from '@/theme/tokens'
import { formatBytes } from '@/utils/formatBytes'
import { RevokeDialog } from './RevokeDialog'
import { ShareTable, ShareTableRow } from './ShareTable'
import { StopUpdatesButton } from './StopUpdatesButton'

function TargetAvatar({ share: { type, recipient } }: { share: Share }) {
  if (type === 'user' && recipient) return <UserAvatar name={recipient.username} size={iconSize.medium} />
  const Icon = type === 'link' ? LinkIcon : DeletedUserIcon
  return <Icon aria-hidden sx={{ fontSize: iconSize.medium, color: 'text.secondary' }} />
}

export function OutgoingList() {
  const t = useT()
  const { data, error, reload } = useResource(loadShares)
  const { state: nodes } = useNodes({ type: 'view', view: 'shared' })
  const [revoking, setRevoking] = useState<Share | null>(null)
  const updates = useShareUpdates()
  const items = useMemo(() => new Map(nodes?.items.map((item) => [item.id, item])), [nodes])

  // Items in the trash are missing from the list of nodes, and the server does not deliver them.
  const nameOf = (ids: readonly string[], known: readonly FileItem[]) => {
    if (known.length > 0) return describeNames([...known.map(({ label }) => label), ...Array<string>(ids.length - known.length).fill('')])
    return t(nodes?.status === 'ready' ? 'sharing.inTrash' : 'sharing.itemsUnnamed')
  }

  if (error) return <ErrorState title={t('sharing.sharesNotLoaded')} description={error} onRetry={reload} />
  if (!data || nodes?.status === 'loading') return <ListSkeleton label={t('sharing.loadingShares')} />
  if (data.shares.length === 0) {
    return (
      <EmptyState
        icon={SharedIcon}
        title={t('sharing.nothingSharedByMe')}
        description={t('sharing.nothingSharedByMeHint')}
      />
    )
  }
  return (
    <>
      {!data.link_policy.enabled && data.shares.some(({ type }) => type === 'link') && (
        <Alert severity="info" variant="outlined" sx={{ mb: 2 }}>
          {t('sharing.ownLinksOff')}
        </Alert>
      )}
      <ShareTable label={t('sharing.sharedByMe')} personLabel={t('sharing.sharedWith')}>
        {data.shares.map((share) => {
          const known = share.node_ids.flatMap((id) => items.get(id) ?? [])
          const [item] = known
          const name = nameOf(share.node_ids, known)
          const target = shareTarget(share)
          const size = share.item_count === 1 ? item?.size : undefined
          return (
            <ShareTableRow
              key={share.id}
              icon={item ? <FileIcon item={item} size={26} /> : <CategoryIcon category="file" size={26} />}
              name={name}
              person={{ avatar: <TargetAvatar share={share} />, name: <bdi>{target}</bdi> }}
              amount={typeof size === 'number' ? formatBytes(size) : t('common.items', { count: share.item_count })}
              sharedAt={share.created_at}
              expiresAt={share.expires_at}
              summary="expiry"
              note={describeUpdates(share, updates)}
              actions={
                <>
                  <StopUpdatesButton share={share} onStopped={reload} />
                  <Tooltip title={t(share.type === 'link' ? 'sharing.revokeLink' : 'sharing.stopSharing')}>
                    <IconButton
                      aria-label={t('sharing.revokeItemFor', { name, target })}
                      onClick={() => setRevoking(share)}
                      sx={{ '&:hover': { color: 'error.main' } }}
                    >
                      {share.type === 'link' ? <RevokeLinkIcon /> : <RevokePersonIcon />}
                    </IconButton>
                  </Tooltip>
                </>
              }
            />
          )
        })}
      </ShareTable>
      <RevokeDialog share={revoking} onClose={() => setRevoking(null)} onRevoked={reload} />
    </>
  )
}
