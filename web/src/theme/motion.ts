import { keyframes } from '@mui/material/styles'

export const duration = { fast: 120, normal: 200 } as const

const EASE_OUT = 'cubic-bezier(0.2, 0, 0, 1)'

// Without an end frame, each animation ends in the element's own style.
const fadeFrames = keyframes({ from: { opacity: 0 } })
const popFrames = keyframes({ from: { opacity: 0, transform: 'scale(0.8)' } })

const enter = (frames: ReturnType<typeof keyframes>, time: number) => ({
  animation: `${frames} ${time}ms ${EASE_OUT} backwards`,
})

const transition = (time: number, ...properties: string[]) => ({
  transition: properties.map((property) => `${property} ${time}ms ${EASE_OUT}`).join(', '),
})

/** Style fragments for any component: `sx={{ p: 2, ...motion.fade }}`. Entrances play on mount; a new `key` replays them. */
export const motion = {
  /** For pages, cards, panels and lists; nothing moves. */
  fade: enter(fadeFrames, duration.normal),
  /** For small icons that confirm something. */
  pop: enter(popFrames, duration.normal),
  /** Softens changes of color, for example on hover and selection. */
  colors: transition(duration.fast, 'background-color', 'border-color', 'color'),
  /** For icons that rotate with a state. */
  turn: transition(duration.normal, 'transform'),
  /** Fades slightly while pressed; a change of size would lose clicks at the edge. */
  press: {
    ...transition(duration.fast, 'background-color', 'border-color', 'color', 'box-shadow', 'opacity'),
    '&:active': { opacity: 0.8 },
  },
}

/** Applied to everything while animations are off, in the settings or in the system. */
export const noMotion = {
  animationDelay: '0s !important',
  animationDuration: '0.01ms !important',
  animationIterationCount: '1 !important',
  transitionDelay: '0s !important',
  transitionDuration: '0.01ms !important',
  scrollBehavior: 'auto !important',
}
