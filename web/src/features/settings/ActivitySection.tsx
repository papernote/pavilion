import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { AccountEvent } from '@/services/api/types'
import { cleanText } from '@/utils/foreignText'
import { formatDateTime } from '@/utils/formatTime'
import { describeEvent } from './eventLabels'
import { ResourceList } from './ResourceList'

const loadEvents = (signal: AbortSignal) => api.get<{ events: AccountEvent[] }>('/account/events', { signal })

export function ActivitySection() {
  const t = useT()
  const { data, error, reload } = useResource(loadEvents)
  return (
    <SectionCard title={t('settings.accountActivity')} description={t('settings.accountActivityHelp')}>
      <ResourceList items={data?.events} error={error} onRetry={reload} emptyText={t('settings.noActivity')}>
        {(event) => {
          const time = formatDateTime(event.at)
          return (
            <SettingRow
              key={event.id}
              label={describeEvent(event.type)}
              description={event.ip ? t('settings.eventFrom', { time, address: cleanText(event.ip) }) : time}
              control={null}
            />
          )
        }}
      </ResourceList>
    </SectionCard>
  )
}
