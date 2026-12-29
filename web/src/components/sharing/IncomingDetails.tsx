import Alert from '@mui/material/Alert'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { CodeGroups } from '@/components/common/CodeGroups'
import { ForeignText } from '@/components/common/ForeignText'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { describeExpiry } from '@/features/sharing/describeShare'
import type { IncomingEntry } from '@/features/sharing/incomingShares'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { formatBytes } from '@/utils/formatBytes'
import { formatDateTime } from '@/utils/formatDate'
import { SenderDescription } from './SenderDescription'

interface IncomingDetailsProps {
  entry: IncomingEntry
  name: string
  onClose: () => void
}

export function IncomingDetails({ entry, name, onClose }: IncomingDetailsProps) {
  const t = useT()
  const { share, fingerprint, opened } = entry
  const readable = typeof opened !== 'string'
  const [only] = readable && opened.length === 1 ? opened : []
  const description = only?.item.readable ? only.item.meta.description : undefined
  const fingerprintLabel = readable
    ? t(only?.file ? 'sharing.senderFingerprintFile' : 'sharing.senderFingerprintItems')
    : t('sharing.senderFingerprintUnproven')
  const dates = { date: formatDateTime(share.created_at), expiry: describeExpiry(share.expires_at) }
  const sender = (
    <Typography
      component="span"
      variant="inherit"
      sx={{ px: 0.75, py: 0.25, borderRadius: 1, color: 'text.primary', bgcolor: 'background.default', boxDecorationBreak: 'clone' }}
    >
      <ForeignText>{share.owner.username}</ForeignText>
    </Typography>
  )
  return (
    <ResponsiveDialog open onClose={onClose} maxWidth="sm" title={<ForeignText maxLength={255}>{name}</ForeignText>}>
      <Stack spacing={2}>
        <Typography variant="body2">
          <Trans id="sharing.senderClaim" values={{ name: sender }} />{' '}
          {only?.file ? t('sharing.sharedOnWithSize', { ...dates, size: formatBytes(only.file.size) }) : t('sharing.sharedOn', dates)}
        </Typography>
        {fingerprint ? (
          <>
            <Typography variant="body2" sx={{ fontWeight: 550 }}>
              {fingerprintLabel}
            </Typography>
            <CodeGroups label={fingerprintLabel} code={fingerprint} />
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              <Trans id="sharing.compareSenderCode" values={{ name: sender }} />
            </Typography>
          </>
        ) : (
          <Alert severity="error" variant="outlined">
            {t('sharing.senderKeyUnusable')}
          </Alert>
        )}
        {description && <SenderDescription>{description}</SenderDescription>}
      </Stack>
    </ResponsiveDialog>
  )
}
