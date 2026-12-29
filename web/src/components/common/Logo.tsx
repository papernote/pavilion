import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { fadingLabel } from '@/components/navigation/fadingLabel'

const LogoMark = ({ large }: { large: boolean }) => (
  <Box
    component="img"
    src="/logo.svg"
    alt=""
    width={large ? 70 : 44}
    height={large ? 41 : 26}
    sx={{ display: 'block', flexShrink: 0 }}
  />
)

export function Logo({ collapsed = false, large = false }: { collapsed?: boolean; large?: boolean }) {
  return (
    <Box sx={{ display: 'inline-flex', alignItems: 'center', gap: large ? 2 : 1.25 }}>
      <LogoMark large={large} />
      {/* Mako's capitals sit slightly below the middle of their line. */}
      <Typography
        component="span"
        sx={{
          fontSize: large ? '1.75rem' : '1.0625rem',
          fontWeight: 600,
          lineHeight: 1,
          position: 'relative',
          top: '-0.04em',
          ...fadingLabel(collapsed),
        }}
      >
        Pavilion
      </Typography>
    </Box>
  )
}
