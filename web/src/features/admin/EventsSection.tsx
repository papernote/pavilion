import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import { useState } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { describeEvent } from '@/features/settings/eventLabels'
import { ResourceList } from '@/features/settings/ResourceList'
import { useAction } from '@/hooks/useAction'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { AccountEvent } from '@/services/api/types'
import { formatDateTime } from '@/utils/formatDate'

const fetchEvents = (before?: AccountEvent['id'], signal?: AbortSignal) =>
  api.get<{ events: AccountEvent[] }>('/admin/events', { query: { before }, ...(signal && { signal }) })
const loadFirst = (signal: AbortSignal) => fetchEvents(undefined, signal)

function EventOrigin({ event }: { event: AccountEvent }) {
  const time = formatDateTime(event.at)
  if (!event.ip) return time
  return <Trans id="settings.eventFrom" values={{ time, address: <ForeignText>{event.ip}</ForeignText> }} />
}

export function EventsSection() {
  const t = useT()
  const { data, error, reload } = useResource(loadFirst)
  const { busy, error: olderError, run } = useAction()
  const [older, setOlder] = useState<AccountEvent[]>([])
  const [atEnd, setAtEnd] = useState(false)
  const events = data && [...data.events, ...older]
  const last = events?.at(-1)

  const loadOlder = () => {
    if (!last) return
    void run(async () => {
      const { events: page } = await fetchEvents(last.id)
      setOlder([...older, ...page])
      setAtEnd(page.length === 0)
    })
  }

  return (
    <SectionCard title={t('admin.securityEvents')} description={t('admin.securityEventsHelp')}>
      <ResourceList items={events ?? undefined} error={error} onRetry={reload} emptyText={t('admin.noEvents')}>
        {(event) => (
          <SettingRow
            key={event.id}
            label={
              event.username ? (
                <Trans
                  id="admin.eventOfUser"
                  values={{ event: describeEvent(event.type), user: <ForeignText>{event.username}</ForeignText> }}
                />
              ) : (
                describeEvent(event.type)
              )
            }
            description={
              <span style={{ overflowWrap: 'anywhere' }}>
                {event.detail ? (
                  <Trans
                    id="admin.eventWithDetail"
                    values={{
                      origin: <EventOrigin event={event} />,
                      detail: <ForeignText maxLength={300}>{event.detail}</ForeignText>,
                    }}
                  />
                ) : (
                  <EventOrigin event={event} />
                )}
              </span>
            }
            control={null}
          />
        )}
      </ResourceList>
      {olderError && (
        <Alert severity="error" variant="outlined" sx={{ mt: 2 }}>
          {olderError}
        </Alert>
      )}
      {last && !atEnd && (
        <Button color="inherit" variant="outlined" onClick={loadOlder} loading={busy} sx={{ mt: 2 }}>
          {t('admin.loadOlderEvents')}
        </Button>
      )}
    </SectionCard>
  )
}
