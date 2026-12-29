import Button from '@mui/material/Button'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { type PlainMessageKey, useT } from '@/i18n'
import { type InstallSupport, promptInstall, useInstallSupport } from '@/services/pwa/install'
import { useUpdateState } from '@/services/pwa/updates'

const HINTS: Record<Exclude<InstallSupport, 'none'>, PlainMessageKey> = {
  installed: 'app.installed',
  prompt: 'app.installHint',
  ios: 'app.installHintIos',
}

/** Hidden where the browser offers neither an installation nor an update. */
export function AppCard({ onReload = () => window.location.reload() }: { onReload?: () => void }) {
  const t = useT()
  const support = useInstallSupport()
  const { available, held } = useUpdateState()
  if (support === 'none' && !available) return null
  return (
    <SectionCard title={t('app.installCard')}>
      {available && (
        <SettingRow
          label={t('app.newVersion')}
          description={t(held ? 'app.reloadLater' : 'app.reloadToUse')}
          control={
            <Button variant="outlined" color="inherit" disabled={held} onClick={onReload}>
              {t('app.reload')}
            </Button>
          }
        />
      )}
      {support !== 'none' && (
        <SettingRow
          label={t('app.install')}
          description={t(HINTS[support])}
          control={
            support === 'prompt' && (
              <Button variant="outlined" color="inherit" onClick={() => void promptInstall()}>
                {t('app.installApp')}
              </Button>
            )
          }
        />
      )}
    </SectionCard>
  )
}
