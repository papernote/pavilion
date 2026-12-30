import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Chip from '@mui/material/Chip'
import { ForeignText } from '@/components/common/ForeignText'
import { SettingRow } from '@/components/common/SectionCard'
import { describeExpiry } from '@/features/sharing/describeShare'
import { useT } from '@/i18n'
import type { Token } from '@/services/api/types'
import { cleanText } from '@/utils/foreignText'
import { formatDate, formatDateTime } from '@/utils/formatDate'
import { scopeLabel } from './scopes'

interface TokenRowProps {
  token: Token
  showOwner?: boolean
  onRevoke: () => void
}

export function TokenRow({ token, showOwner = false, onRevoke }: TokenRowProps) {
  const t = useT()
  const { name, scopes, user, created_at, expires_at, last_used_at, device_id } = token
  const facts = [
    ...(showOwner ? [t('tokens.owner', { name: cleanText(user.username) })] : []),
    t('tokens.created', { date: formatDate(created_at) }),
    t('tokens.expiry', { expiry: describeExpiry(expires_at) }),
    last_used_at === null ? t('tokens.neverUsed') : t('tokens.lastUsed', { time: formatDateTime(last_used_at) }),
    device_id === null ? t('tokens.noDevice') : t('tokens.boundToDevice'),
  ]
  return (
    <SettingRow
      label={<ForeignText>{name}</ForeignText>}
      description={
        <>
          {facts.join(' ')}
          <Box component="span" sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5, mt: 0.75 }}>
            {scopes.map((scope) => (
              <Chip key={scope} component="span" size="small" variant="outlined" label={scopeLabel(scope)} />
            ))}
          </Box>
        </>
      }
      control={
        <Button color="error" aria-label={t('sharing.revokeItem', { name: cleanText(name) })} onClick={onRevoke}>
          {t('sharing.revoke')}
        </Button>
      }
    />
  )
}
