import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import LinearProgress from '@mui/material/LinearProgress'
import Typography from '@mui/material/Typography'
import type { DirectDownload } from '@/features/sharing/useDirectDownload'
import { useT } from '@/i18n'
import { formatBytes } from '@/utils/formatBytes'

export function DownloadStatus({ state, onCancel }: { state: DirectDownload; onCancel: () => void }) {
  const t = useT()
  switch (state.status) {
    case 'idle':
      return null
    case 'running':
      return (
        <Box role="status">
          <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 2 }}>
            <Typography variant="body2">
              {state.waiting
                ? t('sharing.waitingForConnection')
                : t('sharing.downloading', { received: formatBytes(state.received), size: formatBytes(state.size) })}
            </Typography>
            <Button color="inherit" onClick={onCancel}>
              {t('common.cancel')}
            </Button>
          </Box>
          <LinearProgress
            aria-label={t('sharing.downloadProgress')}
            variant="determinate"
            value={state.size > 0 ? Math.min(100, (state.received / state.size) * 100) : 100}
          />
        </Box>
      )
    case 'done':
      return (
        <Alert severity="success" variant="outlined">
          {t('sharing.downloadDone')}
        </Alert>
      )
    case 'failed':
      return (
        <Alert severity="error" variant="outlined">
          {state.message}
        </Alert>
      )
  }
}
