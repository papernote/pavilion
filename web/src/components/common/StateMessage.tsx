import ErrorIcon from '@mui/icons-material/ErrorOutlined'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import type { SvgIconProps } from '@mui/material/SvgIcon'
import Typography from '@mui/material/Typography'
import type { ComponentType, ReactNode } from 'react'
import { useT } from '@/i18n'
import { iconSize } from '@/theme/tokens'

export interface EmptyStateProps {
  icon: ComponentType<SvgIconProps>
  title: string
  description?: ReactNode
  action?: ReactNode
}

export function EmptyState({ icon: Icon, title, description, action }: EmptyStateProps) {
  return (
    <Box sx={{ display: 'grid', justifyItems: 'center', textAlign: 'center', px: 2, py: { xs: 8, md: 12 } }}>
      <Icon aria-hidden sx={{ fontSize: iconSize.large, color: 'text.secondary', mb: 2 }} />
      <Typography variant="h2">{title}</Typography>
      {description && (
        <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.5, maxWidth: 400 }}>
          {description}
        </Typography>
      )}
      {action && <Box sx={{ mt: 3 }}>{action}</Box>}
    </Box>
  )
}

export interface ErrorStateProps {
  title?: string
  description?: ReactNode
  onRetry?: () => void
  retryLabel?: string
}

export function ErrorState({ title, description, onRetry, retryLabel }: ErrorStateProps) {
  const t = useT()
  return (
    <Box role="alert">
      <EmptyState
        icon={ErrorIcon}
        title={title ?? t('errors.genericTitle')}
        description={description}
        action={
          onRetry && (
            <Button variant="outlined" color="inherit" onClick={onRetry}>
              {retryLabel ?? t('common.tryAgain')}
            </Button>
          )
        }
      />
    </Box>
  )
}
