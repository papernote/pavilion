import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { UsageBar } from '@/components/common/UsageBar'
import { useT } from '@/i18n'
import { useStorage } from './useStorage'

/** Heading and amounts in one line, with a bar below where there is a limit. */
export function StorageMeter() {
  const t = useT()
  const { percent, label, text, color } = useStorage()
  return (
    <Box role="group" aria-label={t('app.storage')} sx={{ whiteSpace: 'nowrap' }}>
      <Typography variant="caption" component="div" sx={{ display: 'flex', justifyContent: 'space-between', gap: 1, color: 'text.secondary' }}>
        <span>{t('app.storage')}</span>
        <span>{text}</span>
      </Typography>
      {percent !== null && (
        <Box sx={{ mt: 0.75 }}>
          <UsageBar value={percent} color={color} label={label} />
        </Box>
      )}
    </Box>
  )
}
