import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { paths } from '@/app/paths'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { UsageBar } from '@/components/common/UsageBar'
import { useResource } from '@/hooks/useResource'
import { currentLanguage, type Translate, useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { AdminStatus } from '@/services/api/types'
import { formatBytes } from '@/utils/formatBytes'
import { formatDateTime } from '@/utils/formatDate'

const DAY = 86_400_000
const loadStatus = async (signal: AbortSignal) => ({
  status: await api.get<AdminStatus>('/admin/status', { signal }),
  now: Date.now(),
})

function formatUptime(t: Translate, seconds: number): string {
  const days = Math.floor(seconds / 86_400)
  const hours = Math.floor((seconds % 86_400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  if (days > 0) return t('admin.uptimeDays', { days, hours })
  return hours > 0 ? t('admin.uptimeHours', { hours, minutes }) : t('admin.uptimeMinutes', { minutes })
}

const Fact = ({ label, value, children }: { label: string; value: string | number; children?: ReactNode }) => (
  <SettingRow
    label={label}
    control={
      <Stack spacing={0.75} sx={{ minWidth: children ? 180 : undefined }}>
        <Typography variant="body2" sx={{ textAlign: 'right' }}>
          {value}
        </Typography>
        {children}
      </Stack>
    }
  />
)

export function StatusSection() {
  const t = useT()
  const { data, error, reload } = useResource(loadStatus)
  if (error && !data) return <ErrorState title={t('admin.statusLoadFailed')} description={error} onRetry={reload} />
  if (!data) return <ListSkeleton label={t('admin.statusLoading')} />
  const { status, now } = data
  const { disk_free_bytes: free, disk_total_bytes: total, tls_not_after: tls } = status
  const isAlmostFull = total > 0 && free < total * 0.1
  return (
    <Stack spacing={3}>
      {tls !== null && tls < now + 14 * DAY && (
        <Alert severity="error" variant="outlined">
          {tls <= now ? t('admin.tlsExpired') : t('admin.tlsExpires', { time: formatDateTime(tls) })}
        </Alert>
      )}
      {status.scheduled_deletions > 0 && (
        <Alert
          severity="error"
          variant="outlined"
          action={
            <Button color="inherit" size="small" component={Link} to={`${paths.admin}/users`}>
              {t('admin.showUsers')}
            </Button>
          }
        >
          {t('admin.deletionsWaiting', { count: status.scheduled_deletions })}
        </Alert>
      )}
      {isAlmostFull && (
        <Alert severity="error" variant="outlined">
          {t('admin.diskAlmostFull')}
        </Alert>
      )}
      <SectionCard
        title={t('admin.server')}
        actions={
          <Button color="inherit" onClick={reload}>
            {t('common.refresh')}
          </Button>
        }
      >
        <Fact label={t('admin.version')} value={status.version} />
        <Fact label={t('admin.runningFor')} value={formatUptime(t, status.uptime_seconds)} />
        <Fact label={t('admin.databaseSchema')} value={status.schema_version} />
        <Fact label={t('admin.tlsValidUntil')} value={tls === null ? t('admin.tlsNotUsed') : formatDateTime(tls)} />
      </SectionCard>
      <SectionCard title={t('common.storage')} description={t('admin.storageHelp')}>
        <Fact label={t('admin.users')} value={status.users.toLocaleString(currentLanguage())} />
        <Fact label={t('admin.filesAndFolders')} value={status.nodes.toLocaleString(currentLanguage())} />
        <Fact label={t('admin.encryptedData')} value={formatBytes(status.stored_bytes)} />
        <Fact
          label={t('admin.freeDiskSpace')}
          value={
            total > 0
              ? t('admin.freeOf', { free: formatBytes(free), total: formatBytes(total) })
              : t('common.unknown')
          }
        >
          {total > 0 && (
            <UsageBar
              value={((total - free) / total) * 100}
              color={isAlmostFull ? 'error' : 'primary'}
              label={t('common.usedOf', { used: formatBytes(total - free), total: formatBytes(total) })}
            />
          )}
        </Fact>
      </SectionCard>
    </Stack>
  )
}
