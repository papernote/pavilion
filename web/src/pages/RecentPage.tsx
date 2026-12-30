import Icon from '@mui/icons-material/ScheduleOutlined'
import { PageHeader } from '@/components/common/PageHeader'
import { EmptyState } from '@/components/common/StateMessage'
import { FileBrowser } from '@/components/files/FileBrowser'
import { useT } from '@/i18n'

export function Component() {
  const t = useT()
  return (
    <FileBrowser
      label={t('files.recentFiles')}
      query={{ type: 'view', view: 'recent' }}
      fixedSort={{ key: 'activity', direction: 'desc' }}
      header={() => <PageHeader title={t('common.recent')} />}
      empty={() => <EmptyState icon={Icon} title={t('files.noRecentFiles')} description={t('files.noRecentFilesHint')} />}
    />
  )
}
