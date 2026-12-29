import Box from '@mui/material/Box'

const hash = (text: string) => Array.from(text).reduce((sum, char) => Math.imul(sum ^ char.charCodeAt(0), 16777619) >>> 0, 2166136261)

/** A small landscape in a circle; its arrangement follows from the name. */
export function UserAvatar({ name, size = 28 }: { name: string; size?: number }) {
  const seed = hash(name)
  const pick = (shift: number, from: number, steps: number) => from + ((seed >>> shift) % steps)
  return (
    <Box
      component="svg"
      aria-hidden
      viewBox="0 0 36 36"
      fill="currentColor"
      sx={{ display: 'block', width: size, height: size, flexShrink: 0, borderRadius: '50%', color: 'primary.main' }}
    >
      <rect width="36" height="36" opacity={0.16} />
      <g transform={seed & 1 ? 'matrix(-1 0 0 1 36 0)' : undefined}>
        <circle cx={pick(3, 11, 6)} cy={pick(8, 11, 4)} r={pick(13, 4, 2)} opacity={0.45} />
        <circle cx={pick(17, 25, 5)} cy="33" r={pick(21, 14, 4)} opacity={0.25} />
        <circle cx={pick(25, 7, 6)} cy="42" r={pick(28, 18, 4)} opacity={0.45} />
      </g>
    </Box>
  )
}
