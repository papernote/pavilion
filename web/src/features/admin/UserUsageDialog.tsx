import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useCallback } from 'react'
import { DataTable } from '@/components/admin/DataTable'
import { BarChart } from '@/components/common/BarChart'
import { ForeignText } from '@/components/common/ForeignText'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { useResource } from '@/hooks/useResource'
import { currentLanguage, useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { AdminUser, UsageDay } from '@/services/api/types'
import { dayColumns, fillDays } from './usageDays'

interface UserUsageDialogProps {
  user: AdminUser
  onClose: () => void
}

export function UserUsageDialog({ user, onClose }: UserUsageDialogProps) {
  const t = useT()
  const load = useCallback(
    (signal: AbortSignal) => api.get<{ days: UsageDay[] }>(`/admin/users/${user.id}/api-usage`, { signal }),
    [user.id],
  )
  const { data, error, reload } = useResource(load)
  const bars = fillDays(data?.days ?? []).map(({ day, requests, denied }) => ({
    id: day,
    value: requests,
    detail: t('admin.usageOfDay', {
      day,
      requests: requests.toLocaleString(currentLanguage()),
      denied: denied.toLocaleString(currentLanguage()),
    }),
  }))

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      maxWidth="sm"
      title={<Trans id="admin.userUsageTitle" values={{ name: <ForeignText>{user.username}</ForeignText> }} />}
      description={t('admin.userUsageHelp')}
    >
      {error && !data && <ErrorState title={t('admin.usageLoadFailed')} description={error} onRetry={reload} />}
      {!data && !error && <ListSkeleton rows={3} />}
      {data?.days.length === 0 && <Typography variant="body2">{t('admin.noRecentRequests')}</Typography>}
      {data && data.days.length > 0 && (
        <Stack spacing={3}>
          <BarChart label={t('admin.requestsPerDay')} bars={bars} />
          <DataTable label={t('admin.requestsPerDay')} columns={dayColumns} rows={data.days} rowKey={({ day }) => day} />
        </Stack>
      )}
    </ResponsiveDialog>
  )
}
