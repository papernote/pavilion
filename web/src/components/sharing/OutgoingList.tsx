import LinkIcon from '@mui/icons-material/LinkOutlined'
import SharedIcon from '@mui/icons-material/PeopleOutlined'
import PersonIcon from '@mui/icons-material/PersonOutlined'
import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import { useMemo, useState } from 'react'
import { ListSkeleton } from '@/components/common/Skeletons'
import { EmptyState, ErrorState } from '@/components/common/StateMessage'
import { useNodes } from '@/features/files/useNodes'
import { loadShares } from '@/features/sharing/createShare'
import { describeShare, shareTarget } from '@/features/sharing/describeShare'
import { describeNames } from '@/features/sharing/sharedItems'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import type { Share } from '@/services/api/types'
import { RevokeDialog } from './RevokeDialog'
import { ShareRow, ShareRows } from './ShareRow'

export function OutgoingList() {
  const t = useT()
  const { data, error, reload } = useResource(loadShares)
  const { state: nodes } = useNodes({ type: 'view', view: 'all' })
  const [revoking, setRevoking] = useState<Share | null>(null)
  const names = useMemo(() => new Map(nodes?.items.map(({ id, label }) => [id, label])), [nodes])

  // Items in the trash are missing from the list of nodes, and the server does not deliver them.
  const nameOf = ({ node_ids: ids }: Share) => {
    const known = ids.flatMap((id) => names.get(id) ?? [])
    if (known.length > 0) return describeNames([...known, ...Array<string>(ids.length - known.length).fill('')])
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
      <ShareRows label={t('sharing.sharedByMe')}>
        {data.shares.map((share) => (
          <ShareRow
            key={share.id}
            icon={share.type === 'link' ? <LinkIcon aria-hidden /> : <PersonIcon aria-hidden />}
            title={nameOf(share)}
            details={t('sharing.targetAndDetails', { target: shareTarget(share), details: describeShare(share) })}
            actions={
              <Button
                color="error"
                aria-label={t('sharing.revokeItemFor', { name: nameOf(share), target: shareTarget(share) })}
                onClick={() => setRevoking(share)}
              >
                {t('sharing.revoke')}
              </Button>
            }
          />
        ))}
      </ShareRows>
      <RevokeDialog share={revoking} onClose={() => setRevoking(null)} onRevoked={reload} />
    </>
  )
}
