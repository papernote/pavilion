import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useEffect, useState } from 'react'
import { useCurrentUser } from '@/app/session'
import { AnimationSwitch } from '@/components/common/AnimationSwitch'
import { CodeGroups } from '@/components/common/CodeGroups'
import { LanguageSelect } from '@/components/common/LanguageSelect'
import { SeasonalDecoration } from '@/components/common/SeasonalDecoration'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ThemeSelect } from '@/components/common/ThemeSelect'
import { AppCard } from '@/features/pwa/AppCard'
import { hasLocaleChoice, useT } from '@/i18n'
import { accountFingerprint } from '@/services/crypto'
import { useVault } from '@/services/vault/session'
import { formatBytes } from '@/utils/formatBytes'
import { TrashCard } from './TrashCard'

const Value = ({ children }: { children: string }) => <Typography variant="body2">{children}</Typography>

export function ProfileSection() {
  const t = useT()
  const { username, role, used_bytes: used, quota_bytes: quota } = useCurrentUser()
  const { userId, accountPublicKey } = useVault()
  const [fingerprint, setFingerprint] = useState<string | null>(null)

  useEffect(() => {
    let active = true
    void accountFingerprint(userId, accountPublicKey).then((code) => {
      if (active) setFingerprint(code)
    })
    return () => {
      active = false
    }
  }, [userId, accountPublicKey])

  return (
    <Stack spacing={3}>
      <SectionCard title={t('settings.profile')} decoration={<SeasonalDecoration />}>
        <SettingRow label={t('common.username')} control={<Value>{username}</Value>} />
        <SettingRow
          label={t('settings.role')}
          control={<Value>{role === 'admin' ? t('settings.roleAdmin') : t('settings.roleUser')}</Value>}
        />
        <SettingRow
          label={t('common.storage')}
          control={
            <Value>
              {quota === 0
                ? t('common.used', { used: formatBytes(used) })
                : t('common.usedOf', { used: formatBytes(used), total: formatBytes(quota) })}
            </Value>
          }
        />
      </SectionCard>
      <SectionCard title={t('settings.appearance')}>
        <SettingRow label={t('common.theme')} control={<ThemeSelect />} />
        <SettingRow label={t('settings.animations')} control={<AnimationSwitch />} />
        {hasLocaleChoice() && (
          <SettingRow label={t('common.language')} control={<LanguageSelect />} />
        )}
      </SectionCard>
      <TrashCard />
      <AppCard />
      <SectionCard title={t('settings.fingerprint')} description={t('settings.fingerprintHelp')}>
        {fingerprint ? <CodeGroups label={t('settings.fingerprint')} code={fingerprint} /> : <ListSkeleton rows={1} />}
      </SectionCard>
    </Stack>
  )
}
