import Tab from '@mui/material/Tab'
import Tabs from '@mui/material/Tabs'
import { Navigate, useNavigate, useParams } from 'react-router'
import { paths } from '@/app/paths'
import { PageHeader } from '@/components/common/PageHeader'
import { TabPanel } from '@/components/common/TabPanel'
import { ApiSection } from '@/features/admin/ApiSection'
import { BackupsSection } from '@/features/admin/BackupsSection'
import { EventsSection } from '@/features/admin/EventsSection'
import { InvitesSection } from '@/features/admin/InvitesSection'
import { SettingsSection } from '@/features/admin/SettingsSection'
import { StatusSection } from '@/features/admin/StatusSection'
import { UsersSection } from '@/features/admin/UsersSection'
import { useT } from '@/i18n'

const SECTIONS = [
  { id: 'status', label: 'admin.status', Section: StatusSection },
  { id: 'users', label: 'admin.users', Section: UsersSection },
  { id: 'invites', label: 'admin.invites', Section: InvitesSection },
  { id: 'settings', label: 'common.settings', Section: SettingsSection },
  { id: 'api', label: 'admin.externalApi', Section: ApiSection },
  { id: 'events', label: 'admin.securityEvents', Section: EventsSection },
  { id: 'backups', label: 'admin.backups', Section: BackupsSection },
] as const

function sectionOf(tab: (typeof SECTIONS)[number]['id']) {
  const Section = SECTIONS.find(({ id }) => id === tab)?.Section
  return Section && <Section />
}

export function Component() {
  const t = useT()
  const { section = 'status' } = useParams()
  const navigate = useNavigate()
  const current = SECTIONS.find(({ id }) => id === section)
  if (!current) return <Navigate to={paths.admin} replace />
  return (
    <>
      <PageHeader title={t('common.administration')} />
      <Tabs
        value={current.id}
        onChange={(_event, id: string) => void navigate(`${paths.admin}/${id}`)}
        variant="scrollable"
        scrollButtons="auto"
        allowScrollButtonsMobile
        aria-label={t('admin.sections')}
        sx={{ mb: 3, borderBottom: 1, borderColor: 'divider' }}
      >
        {SECTIONS.map(({ id, label }) => (
          <Tab key={id} value={id} label={t(label)} id={`admin-tab-${id}`} aria-controls={`admin-panel-${id}`} />
        ))}
      </Tabs>
      <TabPanel value={current.id} name="admin" maxWidth={880}>
        {sectionOf}
      </TabPanel>
    </>
  )
}
