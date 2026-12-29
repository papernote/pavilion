import CheckIcon from '@mui/icons-material/Check'
import CopyIcon from '@mui/icons-material/ContentCopyOutlined'
import HideIcon from '@mui/icons-material/VisibilityOffOutlined'
import ShowIcon from '@mui/icons-material/VisibilityOutlined'
import Box from '@mui/material/Box'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import Typography from '@mui/material/Typography'
import { useEffect, useId, useState } from 'react'
import { useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { iconSize } from '@/theme/tokens'
import { useNotify } from './notifications'

interface CopyButtonProps {
  value: string
  label: string
  onCopied?: () => void
}

export function CopyButton({ value, label, onCopied }: CopyButtonProps) {
  const t = useT()
  const notify = useNotify()
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!copied) return
    const timer = setTimeout(() => setCopied(false), 2000)
    return () => clearTimeout(timer)
  }, [copied])

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
      onCopied?.()
    } catch {
      notify({ message: t('common.copyBlocked'), severity: 'error' })
    }
  }

  return (
    <>
      <Tooltip title={copied ? t('common.copied') : label}>
        <IconButton aria-label={label} onClick={() => void copy()}>
          {copied ? <CheckIcon sx={{ fontSize: iconSize.small, ...motion.pop }} /> : <CopyIcon sx={{ fontSize: iconSize.small }} />}
        </IconButton>
      </Tooltip>
      <Box component="span" role="status" className="visually-hidden">
        {copied ? t('common.copied') : ''}
      </Box>
    </>
  )
}

export interface SecretDisplayProps {
  label: string
  value: string
  /** Starts hidden behind a reveal button. */
  concealed?: boolean
  /** Also called when the text is selected and copied by hand. */
  onCopied?: () => void
}

export function SecretDisplay({ label, value, concealed = false, onCopied }: SecretDisplayProps) {
  const t = useT()
  const [visible, setVisible] = useState(!concealed)
  const labelId = useId()
  return (
    <Box role="group" aria-labelledby={labelId}>
      <Typography id={labelId} variant="body2" sx={{ fontWeight: 550, mb: 0.75 }}>
        {label}
      </Typography>
      <Box
        sx={{
          display: 'flex',
          alignItems: 'center',
          gap: 0.5,
          pl: 1.5,
          pr: 0.5,
          py: 0.5,
          border: 1,
          borderColor: 'divider',
          borderRadius: 1,
          bgcolor: 'background.default',
        }}
      >
        <Box
          component="code"
          onCopy={onCopied}
          sx={{
            flex: 1,
            minWidth: 0,
            overflowWrap: 'anywhere',
            userSelect: visible ? 'all' : 'none',
          }}
        >
          {visible ? value : <span aria-label={t('common.hidden')}>{'•'.repeat(16)}</span>}
        </Box>
        {concealed && (
          <IconButton
            aria-label={t(visible ? 'common.hideLabel' : 'common.showLabel', { label })}
            onClick={() => setVisible(!visible)}
          >
            {visible ? (
              <HideIcon sx={{ fontSize: iconSize.small }} />
            ) : (
              <ShowIcon sx={{ fontSize: iconSize.small }} />
            )}
          </IconButton>
        )}
        <CopyButton value={value} label={t('common.copyLabel', { label })} onCopied={onCopied} />
      </Box>
    </Box>
  )
}
