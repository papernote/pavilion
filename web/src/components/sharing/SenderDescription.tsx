import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { useId } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { useT } from '@/i18n'

const MAX_LENGTH = 2000

/** Labels the text, because a sender could word it like a message from Pavilion. */
export function SenderDescription({ children }: { children: string }) {
  const t = useT()
  const id = useId()
  return (
    <Box role="group" aria-labelledby={id}>
      <Typography id={id} variant="body2" sx={{ fontWeight: 550 }}>
        {t('sharing.senderDescription')}
      </Typography>
      <Typography variant="body2" sx={{ color: 'text.secondary', overflowWrap: 'anywhere' }}>
        <ForeignText maxLength={MAX_LENGTH}>{children}</ForeignText>
      </Typography>
    </Box>
  )
}
