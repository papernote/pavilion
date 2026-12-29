import Tab from '@mui/material/Tab'
import Tabs from '@mui/material/Tabs'
import { Navigate, useNavigate, useParams } from 'react-router'
import { paths } from '@/app/paths'
import { PageHeader } from '@/components/common/PageHeader'
import { TabPanel } from '@/components/common/TabPanel'
import { ActivitySection } from '@/features/settings/ActivitySection'
import { DevicesSection } from '@/features/settings/DevicesSection'
import { ProfileSection } from '@/features/settings/ProfileSection'
import { SecuritySection } from '@/features/settings/SecuritySection'
import { TokensSection } from '@/features/tokens/TokensSection'
import { useT } from '@/i18n'

const SECTIONS = [
  { id: 'profile', label: 'settings.profile', Section: ProfileSection },
  { id: 'security', label: 'settings.security', Section: SecuritySection },
  { id: 'devices', label: 'settings.devices', Section: DevicesSection },
  { id: 'tokens', label: 'settings.apiTokens', Section: TokensSection },
  { id: 'activity', label: 'settings.activity', Section: ActivitySection },
] as const

function sectionOf(tab: (typeof SECTIONS)[number]['id']) {
  const Section = SECTIONS.find(({ id }) => id === tab)?.Section
  return Section && <Section />
}

export function Component() {
  const t = useT()
  const { section = 'profile' } = useParams()
  const navigate = useNavigate()
  const current = SECTIONS.find(({ id }) => id === section)
  if (!current) return <Navigate to={paths.settings} replace />
  return (
    <>
      <PageHeader title={t('common.settings')} />
      <Tabs
        value={current.id}
        onChange={(_event, id: string) => void navigate(`${paths.settings}/${id}`)}
        variant="scrollable"
        scrollButtons="auto"
        allowScrollButtonsMobile
        aria-label={t('settings.sections')}
        sx={{ mb: 3, borderBottom: 1, borderColor: 'divider' }}
      >
        {SECTIONS.map(({ id, label }) => (
          <Tab key={id} value={id} label={t(label)} id={`settings-tab-${id}`} aria-controls={`settings-panel-${id}`} />
        ))}
      </Tabs>
      <TabPanel value={current.id} name="settings" maxWidth={760}>
        {sectionOf}
      </TabPanel>
    </>
  )
}
