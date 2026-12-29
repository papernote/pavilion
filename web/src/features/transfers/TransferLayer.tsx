import { useEffect, useSyncExternalStore } from 'react'
import { Outlet } from 'react-router'
import { useSession } from '@/app/session'
import { useNotify } from '@/components/common/notifications'
import { ConflictDialog } from '@/components/uploads/ConflictDialog'
import { DropZone } from '@/components/uploads/DropZone'
import { TransferPanel } from '@/components/uploads/TransferPanel'
import { downloadQueue, isActiveDownload } from '@/features/downloads/downloadQueue'
import { removeTemporaryDownloads } from '@/features/downloads/temporaryFiles'
import { ShareLayer } from '@/features/sharing/ShareLayer'
import { isActive, uploadQueue } from '@/features/uploads/uploadQueue'
import { t } from '@/i18n'
import { useHoldUpdates } from '@/services/pwa/updates'
import { useVault } from '@/services/vault/session'
import { useReportTransfers } from './activity'

/** Surrounds all signed-in pages, so transfers survive navigation. */
export function Component() {
  const { userId } = useVault()
  const { refresh } = useSession()
  const uploads = useSyncExternalStore(uploadQueue.subscribe, uploadQueue.getSnapshot)
  const downloads = useSyncExternalStore(downloadQueue.subscribe, downloadQueue.getSnapshot)
  const notify = useNotify()
  const active = uploads.filter(isActive).length + downloads.filter(isActiveDownload).length
  const isBusy = active > 0
  const uploaded = uploads.filter(({ status }) => status === 'done').length

  useEffect(() => {
    void uploadQueue.restore()
    void removeTemporaryDownloads()
    const lost = uploadQueue.takeLost(userId)
    if (lost === 0) return
    notify({ message: t('transfers.lostUploads', { count: lost }), severity: 'error' })
  }, [userId, notify])

  useHoldUpdates(isBusy)
  useReportTransfers(active)

  useEffect(() => {
    if (!isBusy) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [isBusy])

  useEffect(() => {
    if (uploaded === 0) return
    // Groups the many small files of a folder into one request.
    const timer = setTimeout(() => void refresh().catch(() => undefined), 1000)
    return () => clearTimeout(timer)
  }, [uploaded, refresh])

  return (
    <ShareLayer>
      <Outlet />
      <DropZone />
      <TransferPanel uploads={uploads} downloads={downloads} />
      <ConflictDialog uploads={uploads} />
    </ShareLayer>
  )
}
