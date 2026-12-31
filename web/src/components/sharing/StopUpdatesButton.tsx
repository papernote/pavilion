import StopIcon from '@mui/icons-material/SyncDisabledOutlined'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { shareTarget } from '@/features/sharing/describeShare'
import { useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { Share } from '@/services/api/types'
import { explained } from '@/utils/explained'

/** Shows nothing for shares that do not take new files. */
export function StopUpdatesButton({ share, onStopped }: { share: Share; onStopped: () => void }) {
  const t = useT()
  const [open, setOpen] = useState(false)
  if (!share.updates) return null
  return (
    <>
      <Tooltip title={t('sharing.stopUpdates')}>
        <IconButton aria-label={t('sharing.stopUpdatesFor', { target: shareTarget(share) })} onClick={() => setOpen(true)}>
          <StopIcon />
        </IconButton>
      </Tooltip>
      <ConfirmDialog
        open={open}
        title={t('sharing.stopUpdatesQuestion')}
        description={t('sharing.stopUpdatesHint')}
        confirmLabel={t('sharing.stopUpdates')}
        onConfirm={async () => {
          await explained(api.delete(`/shares/${share.id}/updates`))
          onStopped()
        }}
        onClose={() => setOpen(false)}
      />
    </>
  )
}
