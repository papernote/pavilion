import Button from '@mui/material/Button'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { useRetained } from '@/hooks/useRetained'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { AdminUser } from '@/services/api/types'
import { explained } from '@/utils/explained'
import { cleanText } from '@/utils/foreignText'
import { formatDateTime } from '@/utils/formatDate'

interface ScheduledDeletionsProps {
  users: readonly AdminUser[]
  onCancelled: () => void
}

/** Visible to every administrator, so that a wrong or hostile deletion is noticed in time. */
export function ScheduledDeletions({ users, onCancelled }: ScheduledDeletionsProps) {
  const t = useT()
  const [cancelling, setCancelling] = useState<AdminUser | null>(null)
  const shown = useRetained(cancelling)
  const scheduled = users.flatMap((user) => (user.deletion ? [{ user, deletion: user.deletion }] : []))
  return (
    <>
      {scheduled.length > 0 && (
        <SectionCard title={t('admin.scheduledDeletions')} description={t('admin.scheduledDeletionsHelp')}>
          {scheduled.map(({ user, deletion }) => (
            <SettingRow
              key={user.id}
              label={<ForeignText>{user.username}</ForeignText>}
              description={
                <Trans
                  id="admin.deletionPlanned"
                  values={{ time: formatDateTime(deletion.due_at), name: <ForeignText>{deletion.scheduled_by}</ForeignText> }}
                />
              }
              control={
                <Button
                  variant="outlined"
                  color="inherit"
                  aria-label={t('admin.cancelDeletionOf', { name: cleanText(user.username) })}
                  onClick={() => setCancelling(user)}
                >
                  {t('admin.cancelDeletion')}
                </Button>
              }
            />
          ))}
        </SectionCard>
      )}
      <ConfirmDialog
        open={cancelling !== null}
        title={shown ? t('admin.cancelDeletionTitle', { name: cleanText(shown.username) }) : ''}
        description={t('admin.cancelDeletionText')}
        confirmLabel={t('admin.cancelDeletion')}
        cancelLabel={t('common.back')}
        onConfirm={async () => {
          if (!cancelling) return
          await explained(api.delete(`/admin/users/${cancelling.id}/deletion`), { conflict: t('admin.deletionRunning') })
          onCancelled()
        }}
        onClose={() => setCancelling(null)}
      />
    </>
  )
}
