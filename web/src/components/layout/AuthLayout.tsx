import Box from '@mui/material/Box'
import Paper from '@mui/material/Paper'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import { LanguageMenuButton } from '@/components/common/LanguageSelect'
import { Logo } from '@/components/common/Logo'
import { ThemeMenuButton } from '@/components/common/ThemeSelect'
import { useDocumentTitle } from '@/hooks/useDocumentTitle'
import { motion } from '@/theme/motion'
import { radius, safeArea } from '@/theme/tokens'

export interface AuthLayoutProps {
  title: string
  description?: ReactNode
  children?: ReactNode
  /** Links shown below the card. */
  footer?: ReactNode
}

/** Used by sign-in, setup and recovery. */
export function AuthLayout({ title, description, children, footer }: AuthLayoutProps) {
  useDocumentTitle(title)
  return (
    <Box
      sx={{
        minHeight: '100dvh',
        display: 'flex',
        flexDirection: 'column',
        pt: safeArea.top,
        pr: safeArea.right,
        pb: safeArea.bottom,
        pl: safeArea.left,
      }}
    >
      <Box component="header" sx={{ display: 'flex', justifyContent: 'flex-end', p: { xs: 0.75, md: 2 } }}>
        <LanguageMenuButton />
        <ThemeMenuButton />
      </Box>
      <Box component="main" sx={{ width: '100%', maxWidth: 440, m: 'auto', px: 2, pb: 8 }}>
        <Box sx={{ display: 'flex', justifyContent: 'center', mb: 3 }}>
          <Logo large />
        </Box>
        <Paper variant="outlined" sx={{ borderRadius: `${radius.surface}px`, p: { xs: 2.5, md: 4 }, ...motion.fade }}>
          <Typography variant="h1">{title}</Typography>
          {description && (
            <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.75 }}>
              {description}
            </Typography>
          )}
          {children && <Box sx={{ mt: 3 }}>{children}</Box>}
        </Paper>
        {footer && <Box sx={{ mt: 2.5, textAlign: 'center', typography: 'body2' }}>{footer}</Box>}
      </Box>
    </Box>
  )
}
