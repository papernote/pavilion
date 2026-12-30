import SafeIcon from '@mui/icons-material/LockOutlined'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import { useEffect, useState } from 'react'
import { Link, Navigate, useParams } from 'react-router'
import { paths } from '@/app/paths'
import { PageHeader } from '@/components/common/PageHeader'
import { ListSkeleton } from '@/components/common/Skeletons'
import { EmptyState, ErrorState } from '@/components/common/StateMessage'
import { SafeBrowser } from '@/components/safes/SafeBrowser'
import { SafeUnlockForm } from '@/components/safes/SafeUnlockForm'
import { UserError } from '@/features/files/errors'
import { toDisplayName } from '@/features/files/names'
import { describeSafeError } from '@/features/safes/errors'
import { safeSessions, useOpenSafe, useSafeList } from '@/features/safes/safeSession'
import { useUploadTarget } from '@/features/uploads/uploadTarget'
import { t as translate, useT } from '@/i18n'

/** Files dropped here must not end up in My Files, where the server would learn their size. */
const refuseDrop = () => Promise.reject(new UserError(translate('safes.unlockToDrop')))

function LockedSafe({ safeId }: { safeId: string }) {
  const t = useT()
  const { status, safes, error } = useSafeList()
  const safe = safes.find(({ id }) => id === safeId)
  useUploadTarget(null, t('safes.vault'), refuseDrop)

  if (status === 'loading') return <ListSkeleton rows={3} label={t('common.loading')} />
  if (status === 'error') {
    return <ErrorState title={t('safes.loadFailed')} description={describeSafeError(error)} onRetry={() => void safeSessions.reload()} />
  }
  const name = safe?.name ?? null
  return (
    <>
      <PageHeader title={name === null ? t('safes.vault') : toDisplayName(name)} documentTitle={t('safes.vault')} />
      {name !== null ? (
        <Box sx={{ maxWidth: 400 }}>
          <SafeUnlockForm safeId={safeId} />
        </Box>
      ) : (
        <EmptyState
          icon={SafeIcon}
          title={safe ? t('safes.unreadable') : t('safes.notFound')}
          description={safe ? t('errors.dataCheckFailed') : t('safes.notFoundHint')}
          action={
            <Button component={Link} to={paths.files} variant="outlined" color="inherit">
              {t('common.goToMyFiles')}
            </Button>
          }
        />
      )}
    </>
  )
}

/** Asks for the password only when the page was opened directly; locking an open vault leads back to My Files. */
function Safe({ safeId }: { safeId: string }) {
  const safe = useOpenSafe(safeId)
  const [wasOpen, setWasOpen] = useState(false)
  if (safe && !wasOpen) setWasOpen(true)
  useEffect(() => void safeSessions.reload(), [])
  if (safe) return <SafeBrowser safe={safe} />
  return wasOpen ? <Navigate to={paths.files} replace /> : <LockedSafe safeId={safeId} />
}

export function Component() {
  const { safeId = '' } = useParams()
  return <Safe key={safeId} safeId={safeId} />
}
