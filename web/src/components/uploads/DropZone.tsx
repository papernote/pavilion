import UploadIcon from '@mui/icons-material/FileUploadOutlined'
import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { useEffect, useState, useSyncExternalStore } from 'react'
import { useNotify } from '@/components/common/notifications'
import { describeError } from '@/features/files/errors'
import { collectFromDrop } from '@/features/uploads/collect'
import { uploadQueue } from '@/features/uploads/uploadQueue'
import { getUploadTarget, subscribeToUploadTarget } from '@/features/uploads/uploadTarget'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { radius } from '@/theme/tokens'

/** Browsers repeat dragover at least twice a second while files are above the window. */
const DRAG_TIMEOUT = 1000

const hasFiles = (event: DragEvent) => event.dataTransfer?.types.includes('Files') ?? false

/** Accepts files anywhere in the window. */
export function DropZone() {
  const t = useT()
  const notify = useNotify()
  const target = useSyncExternalStore(subscribeToUploadTarget, getUploadTarget)
  const [dragging, setDragging] = useState(false)

  useEffect(() => {
    // Every element on the way fires its own enter and leave events.
    let depth = 0
    let timer = 0
    const end = () => {
      clearTimeout(timer)
      depth = 0
      setDragging(false)
    }
    const upload = async (data: DataTransfer) => {
      const { folderId, add } = getUploadTarget()
      const collected = await collectFromDrop(data)
      if (collected.unreadable > 0) {
        notify({ message: t('transfers.unreadableItems', { count: collected.unreadable }), severity: 'error' })
      }
      await (add ? add(collected) : uploadQueue.add(collected, folderId))
    }
    const enter = (event: DragEvent) => {
      if (!hasFiles(event)) return
      depth++
      setDragging(true)
    }
    const over = (event: DragEvent) => {
      if (!hasFiles(event)) return
      event.preventDefault()
      // An element that disappears below the pointer never fires its leave event.
      clearTimeout(timer)
      timer = window.setTimeout(end, DRAG_TIMEOUT)
      setDragging(true)
    }
    const leave = (event: DragEvent) => {
      if (!hasFiles(event)) return
      depth = Math.max(0, depth - 1)
      if (depth === 0) end()
    }
    const drop = (event: DragEvent) => {
      if (!hasFiles(event) || !event.dataTransfer) return
      event.preventDefault()
      end()
      upload(event.dataTransfer).catch((error: unknown) => notify({ message: describeError(error), severity: 'error' }))
    }
    window.addEventListener('dragenter', enter)
    window.addEventListener('dragover', over)
    window.addEventListener('dragleave', leave)
    window.addEventListener('drop', drop)
    return () => {
      clearTimeout(timer)
      window.removeEventListener('dragenter', enter)
      window.removeEventListener('dragover', over)
      window.removeEventListener('dragleave', leave)
      window.removeEventListener('drop', drop)
    }
  }, [notify, t])

  if (!dragging) return null
  return (
    <Box
      role="status"
      sx={{
        position: 'fixed',
        inset: 12,
        zIndex: 'tooltip',
        pointerEvents: 'none',
        display: 'grid',
        placeContent: 'center',
        justifyItems: 'center',
        gap: 1,
        bgcolor: 'background.elevated',
        opacity: 0.94,
        border: '2px dashed',
        borderColor: 'primary.main',
        borderRadius: `${radius.surface}px`,
        ...motion.fade,
      }}
    >
      <UploadIcon sx={{ fontSize: 48, color: 'primary.main' }} />
      <Typography variant="h2" sx={{ textAlign: 'center', overflowWrap: 'anywhere', px: 3 }}>
        {target.folderId === null && !target.add
          ? t('transfers.dropToMyFiles')
          : target.label === null
            ? t('transfers.dropToThisFolder')
            : t('transfers.dropTo', { folder: target.label })}
      </Typography>
    </Box>
  )
}
