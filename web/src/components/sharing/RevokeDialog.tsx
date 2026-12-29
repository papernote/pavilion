import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { useRetained } from '@/hooks/useRetained'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { Share } from '@/services/api/types'
import { explained } from '@/utils/explained'

interface RevokeDialogProps {
  share: Share | null
  onClose: () => void
  onRevoked: () => void
}

export function RevokeDialog({ share, onClose, onRevoked }: RevokeDialogProps) {
  const t = useT()
  const shown = useRetained(share)
  const isLink = shown?.type === 'link'
  const username = shown?.recipient?.username
  return (
    <ConfirmDialog
      open={share !== null}
      title={
        isLink ? (
          t('sharing.revokeLinkQuestion')
        ) : username === undefined ? (
          t('sharing.stopSharingWithUnknown')
        ) : (
          <Trans id="sharing.stopSharingWith" values={{ name: <ForeignText>{username}</ForeignText> }} />
        )
      }
      description={t('sharing.revokeHint')}
      confirmLabel={t(isLink ? 'sharing.revokeLink' : 'sharing.stopSharing')}
      destructive
      onConfirm={async () => {
        if (!share) return
        await explained(api.delete(`/shares/${share.id}`))
        onRevoked()
      }}
      onClose={onClose}
    />
  )
}
