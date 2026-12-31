import LinkIcon from '@mui/icons-material/LinkOutlined'
import PersonIcon from '@mui/icons-material/PersonOutlined'
import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Tab from '@mui/material/Tab'
import Tabs from '@mui/material/Tabs'
import Typography from '@mui/material/Typography'
import { type ReactNode, useCallback, useId, useState } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { ListSkeleton } from '@/components/common/Skeletons'
import { SwitchRow } from '@/components/common/SwitchRow'
import type { FileItem } from '@/features/files/item'
import { collectItems, type ShareSelection } from '@/features/sharing/collectItems'
import { loadShares } from '@/features/sharing/createShare'
import { describeShare, describeUpdates, shareTarget } from '@/features/sharing/describeShare'
import { useShareUpdates } from '@/features/sharing/shareUpdates'
import { useResource } from '@/hooks/useResource'
import { type Translate, useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import type { Share } from '@/services/api/types'
import { type CreatedLink, CreatedLinkDialog } from './CreatedLinkDialog'
import { LinkForm } from './LinkForm'
import { PersonForm, type SharedContents } from './PersonForm'
import { RevokeDialog } from './RevokeDialog'
import { ShareRow, ShareRows } from './ShareRow'
import { StopUpdatesButton } from './StopUpdatesButton'

interface ShareDialogProps {
  items: readonly FileItem[]
  onClose: () => void
}

const titleOf = (t: Translate, [first, ...others]: readonly FileItem[]): ReactNode =>
  others.length > 0 ? (
    t('sharing.shareItems', { count: others.length + 1 })
  ) : (
    <Trans id="sharing.shareItem" values={{ name: <ForeignText maxLength={255}>{first?.label ?? ''}</ForeignText> }} />
  )

export function ShareDialog({ items, onClose }: ShareDialogProps) {
  const files = items.flatMap((item) => (item.readable && item.kind === 'file' ? [item] : []))
  if (files.length < items.length) return <ShareFolders items={items} onClose={onClose} />
  return <ShareItems selected={items} items={files} fileCount={files.length} skipped={0} onClose={onClose} />
}

function ShareFolders({ items, onClose }: ShareDialogProps) {
  const t = useT()
  const load = useCallback((signal: AbortSignal) => collectItems(items, signal), [items])
  const { data, error } = useResource(load)
  if (data) return <ShareItems selected={items} {...data} onClose={onClose} />
  return (
    <ResponsiveDialog open onClose={onClose} maxWidth="sm" title={titleOf(t, items)}>
      {error ? (
        <Alert severity="error" variant="outlined">
          {error}
        </Alert>
      ) : (
        <ListSkeleton rows={2} label={t('sharing.lookingForFiles')} />
      )}
    </ResponsiveDialog>
  )
}

interface ShareItemsProps extends ShareSelection {
  selected: readonly FileItem[]
  onClose: () => void
}

function ShareItems({ selected, items, fileCount, skipped, onClose }: ShareItemsProps) {
  const t = useT()
  const { data, error, reload } = useResource(loadShares)
  const [mode, setMode] = useState<'person' | 'link'>('person')
  const [created, setCreated] = useState<CreatedLink | null>(null)
  const [revoking, setRevoking] = useState<Share | null>(null)
  const [busy, setBusy] = useState(false)
  const [updates, setUpdates] = useState(false)
  const updateState = useShareUpdates()
  const id = useId()
  const [only] = selected.length === 1 ? selected : []
  const hasFolder = selected.some(({ kind }) => kind === 'folder')
  const shares = data?.shares.filter(({ node_ids }) => only && node_ids.includes(only.id)) ?? []

  const contents: SharedContents = {
    items,
    contents: [hasFolder && t('sharing.contents', { count: fileCount }), skipped > 0 && t('sharing.unreadableLeftOut', { count: skipped })]
      .filter(Boolean)
      .join(' '),
    updates,
    updatesRow: hasFolder && <SwitchRow label={t('sharing.updatesShare')} checked={updates} disabled={busy} onChange={setUpdates} />,
  }

  if (created) return <CreatedLinkDialog {...created} onClose={onClose} />

  return (
    <>
      <ResponsiveDialog open onClose={onClose} busy={busy} maxWidth="sm" title={titleOf(t, selected)}>
        <Tabs
          value={mode}
          onChange={(_event, value: typeof mode) => setMode(value)}
          variant="fullWidth"
          aria-label={t('sharing.waysToShare')}
          sx={{ mt: -2, mb: 2, borderBottom: 1, borderColor: 'divider' }}
        >
          <Tab value="person" label={t('sharing.person')} disabled={busy} id={`${id}-person`} aria-controls={`${id}-panel`} />
          <Tab value="link" label={t('sharing.publicLink')} disabled={busy} id={`${id}-link`} aria-controls={`${id}-panel`} />
        </Tabs>
        {error && (
          <Alert
            severity="error"
            variant="outlined"
            sx={{ mb: 2 }}
            action={
              <Button color="inherit" size="small" onClick={reload}>
                {t('common.tryAgain')}
              </Button>
            }
          >
            {error}
          </Alert>
        )}
        <Box role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-${mode}`}>
          {mode === 'person' && <PersonForm {...contents} onShared={reload} onBusy={setBusy} />}
          {mode === 'link' && data && (
            <LinkForm {...contents} policy={data.link_policy} onCreated={setCreated} onPolicyChanged={reload} onBusy={setBusy} />
          )}
        </Box>
        {shares.length > 0 && (
          <Typography variant="h3" component="h3" sx={{ mt: 3, mb: 1 }}>
            {t('sharing.sharedWith')}
          </Typography>
        )}
        {shares.length > 0 && (
          <ShareRows label={t('sharing.existingShares')}>
            {shares.map((share) => (
              <ShareRow
                key={share.id}
                icon={share.type === 'link' ? <LinkIcon aria-hidden /> : <PersonIcon aria-hidden />}
                title={shareTarget(share)}
                details={[describeShare(share), describeUpdates(share, updateState)].filter(Boolean).join(' ')}
                actions={
                  <>
                    <StopUpdatesButton share={share} onStopped={reload} />
                    <Button color="error" aria-label={t('sharing.revokeItem', { name: shareTarget(share) })} onClick={() => setRevoking(share)}>
                      {t('sharing.revoke')}
                    </Button>
                  </>
                }
              />
            ))}
          </ShareRows>
        )}
      </ResponsiveDialog>
      <RevokeDialog share={revoking} onClose={() => setRevoking(null)} onRevoked={reload} />
    </>
  )
}
