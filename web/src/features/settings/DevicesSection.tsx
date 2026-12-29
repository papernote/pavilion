import Button from '@mui/material/Button'
import Chip from '@mui/material/Chip'
import Stack from '@mui/material/Stack'
import { useState } from 'react'
import { Link } from 'react-router'
import { paths } from '@/app/paths'
import { useSession } from '@/app/session'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { useActiveTransfers } from '@/features/transfers/activity'
import { useResource } from '@/hooks/useResource'
import { type Translate, useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { AccountSession, Device } from '@/services/api/types'
import { removeDevice } from '@/services/auth/devices'
import { describeError } from '@/services/auth/errors'
import { cleanText } from '@/utils/foreignText'
import { formatDateTime } from '@/utils/formatTime'
import { describeUserAgent } from '@/utils/userAgent'
import { ResourceList } from './ResourceList'

const POLL_INTERVAL = 10_000

const loadDevices = (signal: AbortSignal) => api.get<{ devices: Device[] }>('/devices', { signal })
const loadSessions = (signal: AbortSignal) => api.get<{ sessions: AccountSession[] }>('/account/sessions', { signal })

function seen(t: Translate, { last_seen_at, ip }: { last_seen_at: number; ip: string }) {
  const time = formatDateTime(last_seen_at)
  return ip ? t('settings.lastSeenFrom', { time, address: cleanText(ip) }) : t('settings.lastSeen', { time })
}

async function explained(work: Promise<void>): Promise<void> {
  try {
    await work
  } catch (cause) {
    throw new Error(describeError(cause), { cause })
  }
}

function RemovalText({ device }: { device: Device }) {
  const t = useT()
  if (device.current) return t('settings.removeThisDeviceText')
  return (
    <Trans
      id="settings.removeOtherDeviceText"
      values={{ link: <Link to={`${paths.settings}/security`}>{t('settings.security')}</Link> }}
    />
  )
}

function DevicesCard() {
  const t = useT()
  const { refresh } = useSession()
  const { data, error, reload } = useResource(loadDevices, POLL_INTERVAL)
  const [removing, setRemoving] = useState<Device | null>(null)

  return (
    <SectionCard title={t('settings.devices')} description={t('settings.devicesHelp')}>
      <ResourceList items={data?.devices} error={error} onRetry={reload} emptyText={t('settings.noDevices')}>
        {(device) => (
          <SettingRow
            key={device.id}
            label={<ForeignText>{device.name}</ForeignText>}
            description={seen(t, { last_seen_at: device.last_seen_at, ip: device.last_ip })}
            control={
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                {device.current && <Chip size="small" label={t('settings.thisDevice')} />}
                {device.kind === 'cli' && <Chip size="small" label={t('settings.commandLine')} />}
                <Button
                  color="error"
                  aria-label={t('settings.removeItem', { name: cleanText(device.name) })}
                  onClick={() => setRemoving(device)}
                >
                  {t('common.remove')}
                </Button>
              </Stack>
            }
          />
        )}
      </ResourceList>
      <ConfirmDialog
        open={removing !== null}
        title={
          <Trans id="settings.removeDeviceTitle" values={{ name: <ForeignText>{removing?.name ?? ''}</ForeignText> }} />
        }
        description={removing && <RemovalText device={removing} />}
        confirmLabel={t('settings.removeDevice')}
        destructive
        onConfirm={async () => {
          if (!removing) return
          await explained(removeDevice(removing))
          if (removing.current) await refresh()
          else reload()
        }}
        onClose={() => setRemoving(null)}
      />
    </SectionCard>
  )
}

function SessionsCard() {
  const t = useT()
  const { signOut } = useSession()
  const transfers = useActiveTransfers()
  const { data, error, reload } = useResource(loadSessions)
  const [ending, setEnding] = useState<AccountSession | null>(null)

  return (
    <SectionCard title={t('settings.sessions')} description={t('settings.sessionsHelp')}>
      <ResourceList items={data?.sessions} error={error} onRetry={reload} emptyText={t('settings.noSessions')}>
        {(session) => (
          <SettingRow
            key={session.id}
            label={describeUserAgent(session.user_agent)}
            description={seen(t, session)}
            control={
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                {session.current && <Chip size="small" label={t('settings.thisBrowser')} />}
                <Button
                  color="inherit"
                  aria-label={t('settings.signOutItem', { browser: describeUserAgent(session.user_agent) })}
                  onClick={() => setEnding(session)}
                >
                  {t('common.signOut')}
                </Button>
              </Stack>
            }
          />
        )}
      </ResourceList>
      <ConfirmDialog
        open={ending !== null}
        title={ending?.current ? t('settings.signOutHereTitle') : t('settings.signOutOtherTitle')}
        description={`${t('settings.signOutText')}${ending?.current && transfers > 0 ? ` ${t('auth.transfersStop')}` : ''}`}
        confirmLabel={t('common.signOut')}
        onConfirm={async () => {
          if (!ending) return
          await explained(ending.current ? signOut() : api.delete(`/account/sessions/${ending.id}`))
          if (!ending.current) reload()
        }}
        onClose={() => setEnding(null)}
      />
    </SectionCard>
  )
}

export function DevicesSection() {
  return (
    <Stack spacing={3}>
      <DevicesCard />
      <SessionsCard />
    </Stack>
  )
}
