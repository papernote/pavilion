import { useEffect, useSyncExternalStore } from 'react'
import { Outlet } from 'react-router'
import { useSession } from '@/app/session'
import { useNotify } from '@/components/common/notifications'
import { ConflictDialog } from '@/components/uploads/ConflictDialog'
import { DropZone } from '@/components/uploads/DropZone'
import { SharedFilesDialog } from '@/components/uploads/SharedFilesDialog'
import { TransferPanel } from '@/components/uploads/TransferPanel'
import { downloadQueue, isActiveDownload } from '@/features/downloads/downloadQueue'
import { removeTemporaryDownloads } from '@/features/downloads/temporaryFiles'
import { startAutoLock } from '@/features/safes/autoLock'
import { safeUploads } from '@/features/safes/safeUploads'
import { ShareLayer } from '@/features/sharing/ShareLayer'
import { useBackgroundUploads } from '@/features/uploads/backgroundUploads'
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
  const vaultUploads = useSyncExternalStore(safeUploads.subscribe, safeUploads.getSnapshot)
  const notify = useNotify()
  const allUploads = [...uploads, ...vaultUploads]
  const active = allUploads.filter(isActive).length + downloads.filter(isActiveDownload).length
  const isBusy = active > 0
  const needsPage =
    uploads.some((item) => isActive(item) && !item.background) || vaultUploads.some(isActive) || downloads.some(isActiveDownload)
  const uploaded = allUploads.filter(({ status }) => status === 'done').length

  useEffect(() => {
    void uploadQueue.restore().then((count) => {
      if (count > 0) notify({ message: t('transfers.continuingUploads', { count }), severity: 'info' })
    })
    void removeTemporaryDownloads()
    const lost = uploadQueue.takeLost(userId)
    if (lost === 0) return
    notify({ message: t('transfers.lostUploads', { count: lost }), severity: 'error' })
  }, [userId, notify])

  useEffect(() => startAutoLock(() => notify({ message: t('safes.autoLocked'), severity: 'info' })), [notify])

  useEffect(
    () => safeUploads.onLoss((count) => notify({ message: t('safes.lostUploads', { count }), severity: 'error', stays: true })),
    [notify],
  )

  useHoldUpdates(isBusy)
  useReportTransfers(active)
  useBackgroundUploads(uploads.some(({ background }) => background), refresh)

  useEffect(() => {
    if (!needsPage) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [needsPage])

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
      <TransferPanel uploads={uploads} vaultUploads={vaultUploads} downloads={downloads} />
      <ConflictDialog uploads={uploads} />
      <SharedFilesDialog />
    </ShareLayer>
  )
}
