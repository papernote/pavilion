import LinkOffIcon from '@mui/icons-material/LinkOffOutlined'
import { useCallback, useEffect, useState } from 'react'
import { useParams } from 'react-router'
import { PageHeader } from '@/components/common/PageHeader'
import { ListSkeleton } from '@/components/common/Skeletons'
import { EmptyState, ErrorState } from '@/components/common/StateMessage'
import { PublicLayout } from '@/components/layout/PublicLayout'
import { LinkPasswordForm } from '@/components/sharing/LinkPasswordForm'
import { PublicBundle } from '@/components/sharing/PublicBundle'
import { PublicFile } from '@/components/sharing/PublicFile'
import { removeTemporaryDownloads } from '@/features/downloads/targets'
import { useLinkFragment } from '@/features/sharing/linkFragment'
import { openPublicShare, type PublicShareResult, unlockPublicShare } from '@/features/sharing/publicShare'
import { useResource } from '@/hooks/useResource'
import { type PlainMessageKey, useT } from '@/i18n'

const MESSAGES: Record<Exclude<PublicShareResult['status'], 'ready' | 'locked'>, { title: PlainMessageKey; description: PlainMessageKey }> = {
  incomplete: { title: 'sharing.linkIncomplete', description: 'sharing.linkIncompleteHint' },
  'wrong-secret': { title: 'sharing.linkWrongSecret', description: 'sharing.linkWrongSecretHint' },
  gone: { title: 'sharing.linkGone', description: 'sharing.linkGoneHint' },
  unsupported: { title: 'sharing.fileUnsupported', description: 'sharing.fileUnsupportedHint' },
  damaged: { title: 'sharing.fileDamaged', description: 'sharing.fileDamagedHint' },
}

function PublicShare({ id, fragment }: { id: string; fragment: string | null }) {
  const t = useT()
  const load = useCallback((signal: AbortSignal) => openPublicShare(id, fragment, signal), [id, fragment])
  const { data: opened, error, reload } = useResource(load)
  const [unlocked, setUnlocked] = useState<PublicShareResult | null>(null)
  const data = unlocked ?? opened

  if (data?.status === 'locked') {
    return (
      <>
        <PageHeader title={t('sharing.sharedWithYou')} />
        <LinkPasswordForm onUnlock={async (password) => setUnlocked(await unlockPublicShare(id, fragment, data.kdf, password))} />
      </>
    )
  }
  if (data?.status === 'ready') {
    const [first] = data.entries
    if (data.entries.length === 1 && first?.item.readable && first.file) {
      return <PublicFile item={first.item} file={first.file} expiresAt={data.expiresAt} />
    }
    return <PublicBundle entries={data.entries} expiresAt={data.expiresAt} />
  }
  return (
    <>
      <PageHeader title={t('sharing.sharedWithYou')} />
      {data ? (
        <EmptyState icon={LinkOffIcon} title={t(MESSAGES[data.status].title)} description={t(MESSAGES[data.status].description)} />
      ) : error ? (
        <ErrorState title={t('sharing.fileNotLoaded')} description={error} onRetry={reload} />
      ) : (
        <ListSkeleton rows={2} label={t('sharing.openingFile')} />
      )}
    </>
  )
}

export function Component() {
  const { id = '' } = useParams()
  const fragment = useLinkFragment(id)
  useEffect(() => void removeTemporaryDownloads(), [])
  return (
    <PublicLayout>
      <PublicShare key={`${id}#${fragment ?? ''}`} id={id} fragment={fragment} />
    </PublicLayout>
  )
}
