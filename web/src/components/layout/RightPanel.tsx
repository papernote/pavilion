import CloseIcon from '@mui/icons-material/Close'
import Box from '@mui/material/Box'
import IconButton from '@mui/material/IconButton'
import Typography from '@mui/material/Typography'
import { type ReactNode, useId } from 'react'
import { createPortal } from 'react-dom'
import { BottomSheet } from '@/components/common/BottomSheet'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { layout } from '@/theme/tokens'
import { useShellSlots } from './shellSlots'

export interface RightPanelProps {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
}

/** A side panel on desktop and a bottom sheet on mobile. */
export function RightPanel({ open, onClose, title, children }: RightPanelProps) {
  const t = useT()
  const isMobile = useIsMobile()
  const { panel } = useShellSlots()
  const titleId = useId()

  if (isMobile) {
    return (
      <BottomSheet open={open} onClose={onClose} title={title}>
        <Box sx={{ overflowY: 'auto', px: 2.5, pb: 2 }}>{children}</Box>
      </BottomSheet>
    )
  }
  if (!open || !panel) return null

  return createPortal(
    <Box
      component="aside"
      aria-labelledby={titleId}
      sx={{
        width: layout.rightPanelWidth,
        height: '100%',
        display: 'flex',
        flexDirection: 'column',
        bgcolor: 'background.paper',
        borderLeft: 1,
        borderColor: 'divider',
        ...motion.fade,
      }}
    >
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, pl: 2.5, pr: 1.5, py: 1.5 }}>
        <Typography id={titleId} variant="h2" noWrap sx={{ flex: 1, minWidth: 0 }}>
          {title}
        </Typography>
        <IconButton aria-label={t('app.closePanel')} onClick={onClose}>
          <CloseIcon />
        </IconButton>
      </Box>
      <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', px: 2.5, pb: 2.5 }}>{children}</Box>
    </Box>,
    panel,
  )
}
