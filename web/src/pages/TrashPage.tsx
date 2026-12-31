import Icon from '@mui/icons-material/DeleteOutlined'
import Button from '@mui/material/Button'
import { useCurrentUser } from '@/app/session'
import { PageHeader } from '@/components/common/PageHeader'
import { EmptyState } from '@/components/common/StateMessage'
import { FileBrowser } from '@/components/files/FileBrowser'
import type { NodeQuery } from '@/features/files/nodeStore'
import { useNodes } from '@/features/files/useNodes'
import { useT } from '@/i18n'

const query: NodeQuery = { type: 'view', view: 'trash' }

export function Component() {
  const t = useT()
  const { state } = useNodes(query)
  const { trash_days: count } = useCurrentUser()
  return (
    <FileBrowser
      label={t('common.trash')}
      query={query}
      isTrash
      searchLabel={t('files.searchTrash')}
      fixedSort={{ key: 'trashed', direction: 'desc' }}
      header={({ startEmptyTrash }) => (
        <PageHeader
          title={t('common.trash')}
          description={count === 0 ? t('files.trashKeptHint') : t('files.trashHint', { count })}
          actions={
            state && state.items.length > 0 ? (
              <Button variant="outlined" color="error" onClick={startEmptyTrash}>
                {t('files.emptyTrash')}
              </Button>
            ) : undefined
          }
        />
      )}
      empty={() => <EmptyState icon={Icon} title={t('files.trashEmpty')} description={t('files.trashEmptyHint')} />}
    />
  )
}
