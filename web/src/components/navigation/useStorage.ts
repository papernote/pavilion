import { useCurrentUser } from '@/app/session'
import { useT } from '@/i18n'
import { formatBytes } from '@/utils/formatBytes'

const NEARLY_FULL = 90

/** The space used by the account; `percent` is null without a limit. */
export function useStorage() {
  const t = useT()
  const { used_bytes: used, quota_bytes: quota } = useCurrentUser()
  if (quota === 0) {
    const text = t('common.used', { used: formatBytes(used) })
    return { percent: null, label: text, text, color: 'primary' } as const
  }
  const percent = Math.min(100, (used / quota) * 100)
  const amounts = { used: formatBytes(used), total: formatBytes(quota) }
  const color = percent >= NEARLY_FULL ? 'error' : 'primary'
  return { percent, label: t('common.usedOf', amounts), text: t('app.storageOf', amounts), color } as const
}
