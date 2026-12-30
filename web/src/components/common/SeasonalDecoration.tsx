import Box from '@mui/material/Box'
import { keyframes } from '@mui/material/styles'
import { type ReactNode, useState } from 'react'
import { type Season, seasonOn } from '@/features/seasons/season'
import { avatarColors } from '@/theme/tokens'

const [olive, green, , blue, , terracotta, gold] = avatarColors.dark
const red = '#c2493d'

// Animations have no end state of their own, so each drawing also looks right while motion is off.
const burst = keyframes({ '0%': { transform: 'scale(0.2)', opacity: 0 }, '25%, 70%': { opacity: 1 }, '100%': { transform: 'scale(1.15)', opacity: 0 } })
const fall = keyframes({ '0%': { transform: 'translateY(-16px)', opacity: 0 }, '30%': { opacity: 1 }, '100%': { transform: 'translateY(16px)', opacity: 0 } })
const drift = keyframes({ '0%': { transform: 'translate(10px, -40px) rotate(-60deg)', opacity: 0 }, '20%': { opacity: 1 }, '100%': { transform: 'translate(-14px, 6px) rotate(70deg)', opacity: 0 } })
const sway = keyframes({ from: { transform: 'rotate(-5deg)' }, to: { transform: 'rotate(5deg)' } })
const spin = keyframes({ to: { transform: 'rotate(360deg)' } })

interface ArtProps {
  width: number
  height: number
  sx: object
  children: ReactNode
}

const Art = ({ width, height, sx, children }: ArtProps) => (
  <Box component="svg" viewBox={`0 0 ${width} ${height}`} sx={{ position: 'absolute', width, height, overflow: 'visible', ...sx }}>
    {children}
  </Box>
)

const RAYS = Array.from({ length: 10 }, (_, index) => index * 36)

const fireworks = [
  { right: 96, top: 10, size: 32, color: gold, delay: 0 },
  { right: 56, top: 22, size: 24, color: green, delay: 0.9 },
  { right: 20, top: 6, size: 28, color: terracotta, delay: 1.8 },
].map(({ right, top, size, color, delay }) => (
  <Art key={delay} width={32} height={32} sx={{ right, top, width: size, height: size, animation: `${burst} 3s ease-out ${delay}s infinite backwards` }}>
    {RAYS.map((angle) => (
      <g key={angle} transform={`rotate(${angle} 16 16)`} stroke={color} fill={color} strokeWidth="2" strokeLinecap="round">
        <line x1="16" y1="9" x2="16" y2="4" />
        <circle cx="16" cy="0.5" r="0.6" />
      </g>
    ))}
  </Art>
))

const snow = (
  <Box sx={(theme) => ({ color: '#a9c0d8', ...theme.applyStyles('dark', { color: '#e6edf5' }) })}>
    <Box component="svg" viewBox="0 0 100 10" preserveAspectRatio="none" sx={{ position: 'absolute', left: 0, bottom: 0, width: '100%', height: 11 }}>
      <path fill="currentColor" d="M0 10V7C6 3 12 8 21 7s13-4 22-2 12 4 22 2 11-6 20-4 9 3 15 1v6Z" />
    </Box>
    {[16, 38, 57, 84, 112, 140].map((right, index) => (
      <Box
        key={right}
        sx={{ position: 'absolute', right, top: 12 + ((index * 13) % 26), width: 4, height: 4, borderRadius: '50%', bgcolor: 'currentColor', animation: `${fall} ${3 + (index % 3)}s linear ${index * 0.5}s infinite backwards` }}
      />
    ))}
  </Box>
)

const beach = (
  <>
    <Art width={24} height={24} sx={{ right: 80, top: 8, animation: `${spin} 24s linear infinite` }}>
      <circle cx="12" cy="12" r="5" fill={gold} />
      {RAYS.filter((_, index) => index % 2 === 0).map((angle) => (
        <line key={angle} x1="12" y1="4" x2="12" y2="1" stroke={gold} strokeWidth="2" strokeLinecap="round" transform={`rotate(${angle} 12 12)`} />
      ))}
    </Art>
    <Art width={48} height={36} sx={{ right: 20, bottom: 0 }}>
      <path d="M8 2 36 35M42 17 12 35" stroke={terracotta} strokeWidth="2.5" strokeLinecap="round" fill="none" />
      <path d="M8 2Q12 28 42 19" stroke={blue} strokeWidth="6" strokeLinecap="round" fill="none" />
      <path d="M8 2Q12 28 42 19" stroke="#f7f7f7" strokeWidth="6" strokeDasharray="5 5" fill="none" />
    </Art>
  </>
)

const LEAF = 'M12 1C20 5 22 14 12 20 2 14 4 5 12 1ZM12 6v19'

const autumn = [
  { right: 28, bottom: -2, color: terracotta, sx: { transform: 'rotate(72deg)' } },
  { right: 60, bottom: 4, color: gold, sx: { animation: `${drift} 7s ease-in-out infinite` } },
].map(({ right, bottom, color, sx }) => (
  <Art key={color} width={24} height={26} sx={{ right, bottom, width: 20, height: 22, ...sx }}>
    <path d={LEAF} fill={color} stroke={olive} strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
  </Art>
))

const CLOUD = 'M10 20a8 8 0 0 1 0-16 11 11 0 0 1 20 1 7.5 7.5 0 0 1 1 15Z'

const rain = (
  <>
    {[44, 56, 68].map((right, index) => (
      <Art key={right} width={8} height={12} sx={{ right, top: 32 + (index % 2) * 6, animation: `${fall} 1.8s ease-in ${index * 0.6}s infinite backwards` }}>
        <path d="M4 0q4 6 4 8a4 4 0 0 1-8 0q0-2 4-8Z" fill={blue} />
      </Art>
    ))}
    <Art width={40} height={22} sx={{ right: 40, top: 6 }}>
      {/* The card colour underneath hides the drops behind the see-through cloud. */}
      <Box component="path" d={CLOUD} sx={(theme) => ({ fill: (theme.vars ?? theme).palette.background.paper })} />
      <path d={CLOUD} fill={blue} opacity="0.55" />
    </Art>
  </>
)

const lanterns = [
  { right: 52, drop: 4, delay: 0 },
  { right: 20, drop: 12, delay: -1.3 },
].map(({ right, drop, delay }) => (
  <Art key={right} width={22} height={44} sx={{ right, top: 0, height: 44 + drop, transformOrigin: 'top center', animation: `${sway} 2.8s ease-in-out ${delay}s infinite alternate` }}>
    <line x1="11" y1={-drop / 2} x2="11" y2="10" stroke={gold} />
    <ellipse cx="11" cy="21" rx="11" ry="10" fill={red} />
    <path d="M11 11c-7 5-7 15 0 20M11 11c7 5 7 15 0 20M11 11v20" stroke={gold} fill="none" opacity="0.7" />
    <path d="M6 11h10M6 31h10" stroke={gold} strokeWidth="3" strokeLinecap="round" />
    <path d="M11 33v4m-2 0v6m2-6v7m2-7v6" stroke={gold} strokeLinecap="round" />
  </Art>
))

const SCENES: Record<Season, ReactNode> = {
  newYear: fireworks,
  lunarNewYear: lanterns,
  spring: rain,
  summer: beach,
  autumn,
  winter: snow,
}

/** Fills its positioned parent with today's easter egg, if there is one. */
export function SeasonalDecoration() {
  const [season] = useState(() => seasonOn(new Date()))
  if (!season) return null
  return (
    <Box aria-hidden data-season={season} sx={{ position: 'absolute', inset: 0, overflow: 'hidden', pointerEvents: 'none' }}>
      {SCENES[season]}
    </Box>
  )
}
