import { useState } from 'react'
import { useSession } from '@/app/session'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { useActiveTransfers } from '@/features/transfers/activity'
import { useT } from '@/i18n'

/** Asks before signing out, and warns while files are being transferred. */
export function useConfirmedSignOut() {
  const t = useT()
  const { signOut } = useSession()
  const transfers = useActiveTransfers()
  const [asking, setAsking] = useState(false)
  return {
    requestSignOut: () => setAsking(true),
    dialog: (
      <ConfirmDialog
        open={asking}
        title={t(transfers > 0 ? 'auth.signOutDuringTransfers' : 'auth.signOutTitle')}
        description={t(transfers > 0 ? 'auth.transfersStop' : 'settings.signOutText')}
        confirmLabel={t('common.signOut')}
        onConfirm={signOut}
        onClose={() => setAsking(false)}
      />
    ),
  }
}
