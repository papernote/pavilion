import ClearIcon from '@mui/icons-material/CloseOutlined'
import CollapseIcon from '@mui/icons-material/ExpandMoreOutlined'
import Box from '@mui/material/Box'
import ButtonBase from '@mui/material/ButtonBase'
import IconButton from '@mui/material/IconButton'
import Paper from '@mui/material/Paper'
import Tooltip from '@mui/material/Tooltip'
import Typography from '@mui/material/Typography'
import { useEffect, useId, useState } from 'react'
import { BottomSheet } from '@/components/common/BottomSheet'
import { type DownloadItem, downloadQueue } from '@/features/downloads/downloadQueue'
import { safeUploads } from '@/features/safes/safeUploads'
import { byPriority, downloadRow, summarize, uploadRow } from '@/features/transfers/transfers'
import { type UploadItem, uploadQueue } from '@/features/uploads/uploadQueue'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { layout, radius, safeArea } from '@/theme/tokens'
import { TransferHead } from './TransferHead'
import { TransferRow } from './TransferRow'

const MAX_ROWS = 100
const WIDTH = 340
const SUCCESS_LIFETIME = 8_000
/** The arrow is drawn 12 units wide and the cross next to it 14. */
const ARROW_SCALE = 14 / 12
/** Space around the card on mobile, the same as around notifications. */
const MOBILE_GAP = 8

const floatingCard = {
  position: 'fixed',
  zIndex: 'appBar',
  display: 'flex',
  borderRadius: `${radius.control}px`,
  bgcolor: 'background.elevated',
  boxShadow: '0 4px 16px rgba(0, 0, 0, 0.12)',
  ...motion.fade,
} as const

function clearFinished() {
  uploadQueue.clearFinished()
  safeUploads.clearFinished()
  downloadQueue.clearFinished()
}

interface TransferPanelProps {
  uploads: readonly UploadItem[]
  vaultUploads?: readonly UploadItem[]
  downloads: readonly DownloadItem[]
}

/** A floating panel on desktop; a card above the navigation that opens a sheet on mobile. */
export function TransferPanel({ uploads, vaultUploads = [], downloads }: TransferPanelProps) {
  const t = useT()
  const isMobile = useIsMobile()
  const listId = useId()
  const [expanded, setExpanded] = useState(true)
  const [sheetOpen, setSheetOpen] = useState(false)
  const rows = [
    ...uploads.map((upload) => uploadRow(upload, t)),
    ...vaultUploads.map((upload) => uploadRow(upload, t, safeUploads)),
    ...downloads.map((download) => downloadRow(download, t)),
  ]
  const summary = summarize([...uploads, ...vaultUploads], downloads, rows, t)
  const succeeded = rows.length > 0 && summary.state === 'done'

  useEffect(() => {
    if (!succeeded) return
    const timer = setTimeout(clearFinished, SUCCESS_LIFETIME)
    return () => clearTimeout(timer)
  }, [succeeded])

  if (rows.length === 0) return null

  const shown = rows.toSorted(byPriority).slice(0, MAX_ROWS)
  const list = (
    <Box id={listId} component="ul" aria-label={t('transfers.transfers')} sx={{ listStyle: 'none', m: 0, p: 0, py: 0.5, minHeight: 0, overflowY: 'auto' }}>
      {shown.map((row) => (
        <TransferRow key={row.id} transfer={row} />
      ))}
      {rows.length > shown.length && (
        <Typography component="li" variant="caption" sx={{ display: 'block', px: 2, py: 1, color: 'text.secondary' }}>
          {t('transfers.more', { count: rows.length - shown.length })}
        </Typography>
      )}
    </Box>
  )
  const clearButton = succeeded && (
    <Tooltip title={t('transfers.clear')}>
      <IconButton size="small" color="inherit" aria-label={t('transfers.clear')} onClick={clearFinished}>
        <ClearIcon fontSize="small" />
      </IconButton>
    </Tooltip>
  )

  if (isMobile) {
    return (
      <>
        <Paper
          variant="outlined"
          sx={{
            ...floatingCard,
            left: `calc(${MOBILE_GAP}px + ${safeArea.left})`,
            right: `calc(${MOBILE_GAP}px + ${safeArea.right})`,
            bottom: `calc(${layout.bottomNavHeight + MOBILE_GAP}px + ${safeArea.bottom})`,
            alignItems: 'center',
          }}
        >
          <ButtonBase onClick={() => setSheetOpen(true)} aria-haspopup="dialog" sx={{ flex: 1, minWidth: 0 }}>
            <TransferHead summary={summary} />
          </ButtonBase>
          {clearButton && <Box sx={{ pr: 1, color: 'text.secondary' }}>{clearButton}</Box>}
        </Paper>
        <BottomSheet open={sheetOpen} onClose={() => setSheetOpen(false)} title={summary.title}>
          {list}
        </BottomSheet>
      </>
    )
  }

  return (
    <Paper
      component="section"
      aria-label={t('transfers.transfers')}
      variant="outlined"
      sx={{
        ...floatingCard,
        right: 24,
        bottom: 24,
        width: WIDTH,
        maxHeight: 'min(360px, calc(100dvh - 120px))',
        flexDirection: 'column',
        overflow: 'hidden',
      }}
    >
      <Box sx={{ flexShrink: 0 }}>
        <TransferHead summary={summary}>
          <IconButton
            size="small"
            color="inherit"
            aria-label={expanded ? t('transfers.collapse') : t('transfers.expand')}
            aria-expanded={expanded}
            aria-controls={listId}
            onClick={() => setExpanded(!expanded)}
          >
            <CollapseIcon fontSize="small" sx={{ ...motion.turn, transform: `scale(${ARROW_SCALE}) rotate(${expanded ? 0 : 180}deg)` }} />
          </IconButton>
          {clearButton}
        </TransferHead>
      </Box>
      {expanded && (
        <Box sx={{ display: 'flex', flexDirection: 'column', minHeight: 0, borderTop: 1, borderColor: 'divider' }}>{list}</Box>
      )}
    </Paper>
  )
}
