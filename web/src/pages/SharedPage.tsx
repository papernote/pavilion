import { useSearchParams } from 'react-router'
import { PageHeader } from '@/components/common/PageHeader'
import { SegmentedTabs } from '@/components/common/SegmentedTabs'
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
      <PageHeader
        title={t('sharing.shared')}
        actions={
          <SegmentedTabs
            name="shared"
            label={t('sharing.sharedFiles')}
            value={view}
            onChange={(value) => setParams(value === 'by-me' ? { view: value } : {}, { replace: true })}
            tabs={[
              { value: 'with-me', label: t('sharing.sharedWithMe') },
              { value: 'by-me', label: t('sharing.sharedByMe') },
            ]}
          />
        }
      />
      <TabPanel value={view} name="shared">
        {(tab) => (tab === 'with-me' ? <IncomingList /> : <OutgoingList />)}
      </TabPanel>
    </>
  )
}
