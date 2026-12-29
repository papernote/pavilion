import Box from '@mui/material/Box'
import { useMemo } from 'react'
import { avatarColors } from '@/theme/tokens'
import { avatarOf } from './avatar'

/** A small landscape in a circle; its color, scene and arrangement follow from the name. */
export function UserAvatar({ name, size = 28 }: { name: string; size?: number }) {
  const { color, flipped, shapes } = useMemo(() => avatarOf(name), [name])
  return (
    <Box
      component="svg"
      aria-hidden
      viewBox="0 0 36 36"
      fill="currentColor"
      sx={[
        { display: 'block', width: size, height: size, flexShrink: 0, borderRadius: '50%', color: avatarColors.light[color] },
        (theme) => theme.applyStyles('dark', { color: avatarColors.dark[color] }),
      ]}
    >
      <rect width="36" height="36" opacity={0.16} />
      <g transform={flipped ? 'matrix(-1 0 0 1 36 0)' : undefined}>
        {shapes.map(({ d, opacity }) => (
          <path key={d} d={d} opacity={opacity} />
        ))}
      </g>
    </Box>
  )
}
