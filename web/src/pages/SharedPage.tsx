import Tab from '@mui/material/Tab'
import Tabs from '@mui/material/Tabs'
import { useSearchParams } from 'react-router'
import { PageHeader } from '@/components/common/PageHeader'
import { TabPanel } from '@/components/common/TabPanel'
import { IncomingList } from '@/components/sharing/IncomingList'
import { OutgoingList } from '@/components/sharing/OutgoingList'
import { useT } from '@/i18n'

export function Component() {
  const t = useT()
  const [params, setParams] = useSearchParams()
  const view = params.get('view') === 'by-me' ? 'by-me' : 'with-me'
  return (
    <>
      <PageHeader title={t('sharing.shared')} />
      <Tabs
        value={view}
        onChange={(_event, value: string) => setParams(value === 'by-me' ? { view: value } : {}, { replace: true })}
        aria-label={t('sharing.sharedFiles')}
        sx={{ mb: 3, borderBottom: 1, borderColor: 'divider' }}
      >
        <Tab value="with-me" label={t('sharing.sharedWithMe')} id="shared-tab-with-me" aria-controls="shared-panel-with-me" />
        <Tab value="by-me" label={t('sharing.sharedByMe')} id="shared-tab-by-me" aria-controls="shared-panel-by-me" />
      </Tabs>
      <TabPanel value={view} name="shared">
        {(tab) => (tab === 'with-me' ? <IncomingList /> : <OutgoingList />)}
      </TabPanel>
    </>
  )
}
