import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import { useDocumentTitle } from '@/hooks/useDocumentTitle'

export interface PageHeaderProps {
  title: string
  /** Replaces the title in the browser history, which must not contain decrypted names. */
  documentTitle?: string
  description?: ReactNode
  /** Rendered above the title, for example folder breadcrumbs. */
  breadcrumbs?: ReactNode
  actions?: ReactNode
}

export function PageHeader({ title, documentTitle = title, description, breadcrumbs, actions }: PageHeaderProps) {
  useDocumentTitle(documentTitle)
  return (
    <Box
      component="header"
      sx={{
        display: 'flex',
        flexWrap: 'wrap',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 2,
        mb: 3,
      }}
    >
      <Box sx={{ minWidth: 0 }}>
        {breadcrumbs}
        <Typography variant="h1" sx={{ overflowWrap: 'anywhere' }}>
          {title}
        </Typography>
        {description && (
          <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.5 }}>
            {description}
          </Typography>
        )}
      </Box>
      {actions && <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>{actions}</Box>}
    </Box>
  )
}
