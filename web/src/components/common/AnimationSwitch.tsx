import { useT } from '@/i18n'
import { useAnimations } from '@/theme/useAnimations'
import { TouchSwitch } from './TouchSwitch'

export function AnimationSwitch() {
  const t = useT()
  const { enabled, setEnabled } = useAnimations()
  return <TouchSwitch label={t('settings.animations')} checked={enabled} onChange={setEnabled} />
}
