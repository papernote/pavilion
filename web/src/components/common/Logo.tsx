import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { fadingLabel } from '@/components/navigation/fadingLabel'

const LogoMark = () => <Box component="img" src="/logo.svg" alt="" width={44} height={26} sx={{ display: 'block', flexShrink: 0 }} />

export function Logo({ collapsed = false }: { collapsed?: boolean }) {
  return (
    <Box sx={{ display: 'inline-flex', alignItems: 'center', gap: 1.25 }}>
      <LogoMark />
      {/* Mako's capitals sit slightly below the middle of their line. */}
      <Typography
        component="span"
        sx={{ fontSize: '1.0625rem', fontWeight: 600, lineHeight: 1, position: 'relative', top: '-0.04em', ...fadingLabel(collapsed) }}
      >
        Pavilion
      </Typography>
    </Box>
  )
}
