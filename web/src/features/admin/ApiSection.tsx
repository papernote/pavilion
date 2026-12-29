import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { type Column, DataTable } from '@/components/admin/DataTable'
import { SectionCard } from '@/components/common/SectionCard'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { ResourceList } from '@/features/settings/ResourceList'
import { RevokeTokenDialog } from '@/features/tokens/RevokeTokenDialog'
import { TokenRow } from '@/features/tokens/TokenRow'
import { useResource } from '@/hooks/useResource'
import { currentLanguage, t as translate, useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { ApiUsage, Token } from '@/services/api/types'
import { formatDateTime } from '@/utils/formatDate'
import { SettingSwitch } from './SettingSwitch'
import { useServerSettings } from './useServerSettings'

const loadTokens = (signal: AbortSignal) => api.get<{ tokens: Token[] }>('/admin/tokens', { signal })
const loadUsage = (signal: AbortSignal) => api.get<ApiUsage>('/admin/api-usage', { signal })

const dayColumns: Column<ApiUsage['days'][number]>[] = [
  { id: 'day', label: 'admin.columnDay', render: ({ day }) => day },
  {
    id: 'requests',
    label: 'admin.columnRequests',
    align: 'right',
    render: ({ requests }) => requests.toLocaleString(currentLanguage()),
  },
  {
    id: 'denied',
    label: 'admin.columnDenied',
    align: 'right',
    render: ({ denied }) => denied.toLocaleString(currentLanguage()),
  },
]

const recentColumns: Column<ApiUsage['recent'][number]>[] = [
  { id: 'at', label: 'admin.columnTime', render: ({ at }) => formatDateTime(at) },
  {
    id: 'user',
    label: 'admin.columnUser',
    render: ({ username }) => (username ? <ForeignText>{username}</ForeignText> : translate('admin.unknownUser')),
  },
  { id: 'request', label: 'admin.columnRequest', render: ({ method, route }) => `${method} ${route}` },
  { id: 'status', label: 'admin.columnStatus', align: 'right', render: ({ status }) => status },
  { id: 'ip', label: 'admin.columnAddress', render: ({ ip }) => <ForeignText>{ip}</ForeignText> },
]

function SwitchCard() {
  const t = useT()
  const { settings, error, reload, update } = useServerSettings()
  return (
    <SectionCard title={t('admin.externalApi')} description={t('admin.externalApiHelp')}>
      {settings ? (
        <SettingSwitch
          label={t('admin.externalApi')}
          description={settings.external_api_enabled ? t('admin.externalApiIsOn') : t('admin.externalApiIsOff')}
          checked={settings.external_api_enabled}
          confirmOn={{
            title: t('admin.externalApiOnTitle'),
            text: t('admin.externalApiOnText'),
            label: t('admin.externalApiOn'),
          }}
          confirmOff={{
            title: t('admin.externalApiOffTitle'),
            text: t('admin.externalApiOffText'),
            label: t('admin.externalApiOff'),
          }}
          onChange={(external_api_enabled) => update({ external_api_enabled })}
        />
      ) : error ? (
        <ErrorState title={t('admin.settingLoadFailed')} description={error} onRetry={reload} />
      ) : (
        <ListSkeleton rows={1} />
      )}
    </SectionCard>
  )
}

function TokensCard() {
  const t = useT()
  const { data, error, reload } = useResource(loadTokens)
  const [revoking, setRevoking] = useState<Token | null>(null)
  return (
    <SectionCard title={t('admin.allTokens')} description={t('admin.allTokensHelp')}>
      <ResourceList items={data?.tokens} error={error} onRetry={reload} emptyText={t('admin.noTokens')}>
        {(token) => <TokenRow key={token.id} token={token} showOwner onRevoke={() => setRevoking(token)} />}
      </ResourceList>
      <RevokeTokenDialog token={revoking} path="/admin/tokens" onClose={() => setRevoking(null)} onRevoked={reload} />
    </SectionCard>
  )
}

function UsageCard() {
  const t = useT()
  const { data, error, reload } = useResource(loadUsage)
  const isEmpty = data?.days.length === 0 && data.recent.length === 0
  return (
    <SectionCard title={t('admin.usage')} description={t('admin.usageHelp')}>
      {error && !data && <ErrorState title={t('admin.usageLoadFailed')} description={error} onRetry={reload} />}
      {!data && !error && <ListSkeleton rows={1} />}
      {isEmpty && (
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          {t('admin.noRequests')}
        </Typography>
      )}
      {data && !isEmpty && (
        <Stack spacing={3}>
          <DataTable label={t('admin.requestsPerDay')} columns={dayColumns} rows={data.days} rowKey={({ day }) => day} />
          <DataTable
            label={t('admin.latestRequests')}
            columns={recentColumns}
            rows={data.recent}
            rowKey={(_row, index) => index}
          />
        </Stack>
      )}
    </SectionCard>
  )
}

export function ApiSection() {
  return (
    <Stack spacing={3}>
      <SwitchCard />
      <TokensCard />
      <UsageCard />
    </Stack>
  )
}
