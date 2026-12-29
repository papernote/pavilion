import FolderIcon from '@mui/icons-material/FolderOutlined'
import Button from '@mui/material/Button'
import { Link, useParams } from 'react-router'
import { paths } from '@/app/paths'
import { PageHeader } from '@/components/common/PageHeader'
import { EmptyState } from '@/components/common/StateMessage'
import { FileBrowser } from '@/components/files/FileBrowser'
import { FolderBreadcrumbs } from '@/components/files/FolderBreadcrumbs'
import { NewButton } from '@/components/uploads/NewButton'
import { useNodes } from '@/features/files/useNodes'
import { useUploadTarget } from '@/features/uploads/uploadTarget'
import { useT } from '@/i18n'
import { ApiError } from '@/services/api/client'

export function Component() {
  const t = useT()
  const rootTitle = t('files.myFiles')
  const { folderId = null } = useParams()
  const { state: path } = useNodes(folderId === null ? null : { type: 'path', folderId })
  const folder = path?.items.at(-1)
  const isMissing = path?.status === 'error' && path.error instanceof ApiError && path.error.status < 500 && path.error.status > 0
  useUploadTarget(isMissing ? null : folderId, folder?.label ?? null)

  if (isMissing) {
    return (
      <>
        <PageHeader title={rootTitle} />
        <EmptyState
          icon={FolderIcon}
          title={t('files.folderNotFound')}
          description={t('files.folderNotFoundHint')}
          action={
            <Button component={Link} to={paths.files} variant="outlined" color="inherit">
              {t('files.goToMyFiles')}
            </Button>
          }
        />
      </>
    )
  }

  return (
    <FileBrowser
      key={folderId}
      label={folder?.label ?? rootTitle}
      query={{ type: 'folder', parentId: folderId }}
      header={({ startCreate }) => (
        <PageHeader
          title={folderId === null ? rootTitle : (folder?.label ?? t('files.folder'))}
          documentTitle={rootTitle}
          breadcrumbs={path && <FolderBreadcrumbs path={path.items} />}
          actions={<NewButton folderId={folderId} onNewFolder={() => startCreate(folderId)} />}
        />
      )}
      empty={() => (
        <EmptyState
          icon={FolderIcon}
          title={folderId === null ? t('files.noFiles') : t('files.folderEmpty')}
          description={t('files.addFilesHint')}
        />
      )}
    />
  )
}
