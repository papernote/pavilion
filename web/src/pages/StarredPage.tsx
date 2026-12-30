import Icon from '@mui/icons-material/StarBorderOutlined'
import { PageHeader } from '@/components/common/PageHeader'
import { EmptyState } from '@/components/common/StateMessage'
import { FileBrowser } from '@/components/files/FileBrowser'
import { useT } from '@/i18n'

export function Component() {
  const t = useT()
  return (
    <FileBrowser
      label={t('files.starredFiles')}
      query={{ type: 'view', view: 'starred' }}
      header={() => <PageHeader title={t('common.starred')} />}
      empty={() => <EmptyState icon={Icon} title={t('files.nothingStarred')} description={t('files.nothingStarredHint')} />}
    />
  )
}
