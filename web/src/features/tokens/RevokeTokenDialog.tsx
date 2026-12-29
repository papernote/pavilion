import { Link } from 'react-router'
import { paths } from '@/app/paths'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { useRetained } from '@/hooks/useRetained'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { Token } from '@/services/api/types'
import { explained } from '@/utils/explained'

interface RevokeTokenDialogProps {
  token: Token | null
  /** API collection that holds the token. */
  path: '/tokens' | '/admin/tokens'
  onClose: () => void
  onRevoked: () => void
}

export function RevokeTokenDialog({ token, path, onClose, onRevoked }: RevokeTokenDialogProps) {
  const t = useT()
  const shown = useRetained(token)
  return (
    <ConfirmDialog
      open={token !== null}
      title={<Trans id="tokens.revokeTitle" values={{ name: <ForeignText>{shown?.name ?? ''}</ForeignText> }} />}
      description={
        <>
          {t('tokens.revokeText')}
          {shown?.device_id != null && (
            <>
              {' '}
              {path === '/tokens' ? (
                <Trans
                  id="tokens.revokeOwnDeviceText"
                  values={{ link: <Link to={`${paths.settings}/security`}>{t('settings.security')}</Link> }}
                />
              ) : (
                t('tokens.revokeOtherDeviceText')
              )}
            </>
          )}
        </>
      }
      confirmLabel={t('tokens.revokeToken')}
      destructive
      onConfirm={async () => {
        if (!token) return
        await explained(api.delete(`${path}/${token.id}`))
        onRevoked()
      }}
      onClose={onClose}
    />
  )
}
