import CancelIcon from '@mui/icons-material/CloseOutlined'
import RetryIcon from '@mui/icons-material/ReplayOutlined'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import { type ChangeEvent, useRef } from 'react'
import { useNotify } from '@/components/common/notifications'
import type { Transfer } from '@/features/transfers/transfers'
import { useT } from '@/i18n'

function SelectFileButton({ name, onSelectFile }: { name: string; onSelectFile: (file: File) => string | null }) {
  const t = useT()
  const notify = useNotify()
  const input = useRef<HTMLInputElement>(null)
  const select = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    event.target.value = ''
    const problem = file ? onSelectFile(file) : null
    if (problem) notify({ message: problem, severity: 'error' })
  }
  return (
    <>
      <Button size="small" onClick={() => input.current?.click()} sx={{ flexShrink: 0, px: 1 }}>
        {t('transfers.selectFile')}
      </Button>
      <input ref={input} type="file" hidden aria-label={t('transfers.fileToContinue', { name })} onChange={select} />
    </>
  )
}

export function TransferActions({ transfer }: { transfer: Transfer }) {
  const t = useT()
  const { name, state, onRetry, onSelectFile, onCancel } = transfer
  const needsAttention = state === 'attention'
  return (
    <Box sx={{ display: 'flex', alignItems: 'center', flexShrink: 0 }}>
      {onSelectFile && <SelectFileButton name={name} onSelectFile={onSelectFile} />}
      {onRetry && (
        <Tooltip title={t('common.tryAgain')}>
          <IconButton size="small" aria-label={t('transfers.tryItemAgain', { name })} onClick={onRetry}>
            <RetryIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      )}
      {onCancel && (
        <Tooltip title={needsAttention ? t('transfers.discard') : t('common.cancel')}>
          <IconButton
            size="small"
            aria-label={needsAttention ? t('transfers.discardItem', { name }) : t('transfers.cancelItem', { name })}
            onClick={onCancel}
          >
            <CancelIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      )}
    </Box>
  )
}
