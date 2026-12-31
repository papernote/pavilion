import { useState } from 'react'
import { useCurrentUser, useSession } from '@/app/session'
import { CompactSelect } from '@/components/common/CompactSelect'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { useNotify } from '@/components/common/notifications'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { TRASH_DAYS } from '@/features/files/trash'
import { useAction } from '@/hooks/useAction'
import { useRetained } from '@/hooks/useRetained'
import { useT } from '@/i18n'
import { api, ApiError } from '@/services/api/client'
import { explained } from '@/utils/explained'

interface Shortening {
  days: number
  items: number
}

const countExpired = async (days: number) => (await api.get<{ items: number }>('/trash/cleanup', { query: { days } })).items

export function TrashCard() {
  const t = useT()
  const notify = useNotify()
  const { refresh } = useSession()
  const { trash_days: current, trash_never_allowed: neverAllowed } = useCurrentUser()
  const { busy, error, run } = useAction()
  const [pending, setPending] = useState<Shortening | null>(null)
  const shown = useRetained(pending)

  const save = async (change: Shortening) => {
    await api.post('/trash/cleanup', change)
    await refresh()
    notify(t('settings.trashSaved'))
  }

  const choose = (days: number) =>
    void run(async () => {
      const shorter = days !== 0 && (current === 0 || days < current)
      const items = shorter ? await countExpired(days) : 0
      if (items > 0) setPending({ days, items })
      else await save({ days, items })
    })

  const confirm = async () => {
    if (!pending) return
    try {
      await explained(save(pending), { conflict: t('settings.trashMoreItems') })
    } catch (failure) {
      const { cause } = failure as Error
      if (cause instanceof ApiError && cause.code === 'conflict') setPending({ ...pending, items: await countExpired(pending.days) })
      throw failure
    }
  }

  return (
    <SectionCard title={t('common.trash')}>
      <SettingRow
        label={t('settings.trashDays')}
        description={error ?? t('settings.trashDaysHelp')}
        control={
          <CompactSelect
            label={t('settings.trashDays')}
            value={String(current)}
            options={[...TRASH_DAYS, ...(neverAllowed || current === 0 ? [0] : [])].map((count) => ({
              value: String(count),
              label: count === 0 ? t('settings.trashNever') : t('settings.trashAfterDays', { count }),
            }))}
            disabled={busy}
            error={error !== null}
            onChange={(days) => choose(Number(days))}
          />
        }
      />
      <ConfirmDialog
        open={pending !== null}
        title={shown ? t('settings.trashShorterTitle', { count: shown.items }) : ''}
        description={shown ? t('settings.trashShorterText', { count: shown.days }) : ''}
        confirmLabel={t('common.delete')}
        destructive
        onConfirm={confirm}
        onClose={() => setPending(null)}
      />
    </SectionCard>
  )
}
