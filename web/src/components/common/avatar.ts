import { avatarColors } from '@/theme/tokens'

/** Returns `from` plus a number below `steps`. */
type Pick = (from: number, steps: number) => number

interface Shape {
  d: string
  opacity: number
}

const BACK = 0.25
const FRONT = 0.45

/** A fixed sequence of choices for each name. */
function choicesFor(name: string): Pick {
  let state = Array.from(name).reduce((sum, char) => Math.imul(sum ^ char.charCodeAt(0), 16777619) >>> 0, 2166136261)
  return (from, steps) => {
    state = (state + 0x6d2b79f5) | 0
    let mixed = Math.imul(state ^ (state >>> 15), state | 1)
    mixed ^= mixed + Math.imul(mixed ^ (mixed >>> 7), mixed | 61)
    return from + (((mixed ^ (mixed >>> 14)) >>> 0) % steps)
  }
}

const circle = (x: number, y: number, r: number) => `M${x - r} ${y}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0z`
const crescent = (x: number, y: number, r: number) =>
  `M${x} ${y - r}a${r} ${r} 0 1 0 ${r} ${r}a${r * 0.75} ${r * 0.75} 0 1 1 ${-r} ${-r}z`
const peak = (x: number, top: number, halfWidth: number) => `M${x - halfWidth} 36L${x} ${top}L${x + halfWidth} 36z`
const wave = (y: number, height: number) => `M0 ${y}q4.5 ${-height} 9 0t9 0t9 0t9 0V36H0z`
const pine = (x: number, top: number) => `M${x} ${top}l5 9h-3l4 8h-12l4 -8h-3z`
const dune = (left: number, right: number) => `M0 ${left}C12 ${left - 9} 20 ${right + 9} 36 ${right}V36H0z`

const scenes: Record<string, (pick: Pick) => Shape[]> = {
  hills: (pick) => [
    { d: circle(pick(25, 5), 33, pick(14, 4)), opacity: BACK },
    { d: circle(pick(7, 6), 42, pick(18, 4)), opacity: FRONT },
  ],
  mountains: (pick) => [
    { d: peak(pick(22, 5), pick(12, 4), 17), opacity: BACK },
    { d: peak(pick(9, 5), pick(18, 4), 16), opacity: FRONT },
  ],
  sea: (pick) => [
    { d: wave(pick(20, 3), pick(3, 3)), opacity: BACK },
    { d: wave(pick(26, 3), -pick(3, 3)), opacity: FRONT },
  ],
  forest: (pick) => [
    { d: circle(18, 58, pick(29, 3)), opacity: BACK },
    { d: pine(pick(8, 4), pick(16, 3)), opacity: FRONT },
    { d: pine(pick(22, 5), pick(12, 4)), opacity: FRONT },
  ],
  dunes: (pick) => [
    { d: dune(pick(22, 3), pick(17, 3)), opacity: BACK },
    { d: dune(pick(26, 3), pick(27, 3)), opacity: FRONT },
  ],
}

export const sceneNames = Object.keys(scenes)

export interface Avatar {
  /** Index into the avatar colors of both schemes. */
  color: number
  scene: string
  flipped: boolean
  shapes: Shape[]
}

export function avatarOf(name: string): Avatar {
  const pick = choicesFor(name)
  const color = pick(0, avatarColors.light.length)
  const scene = sceneNames[pick(0, sceneNames.length)] ?? 'hills'
  const flipped = pick(0, 2) === 1
  const light = pick(0, 3) === 0 ? crescent : circle
  const sky = { d: light(pick(11, 6), pick(10, 3), pick(4, 2)), opacity: FRONT }
  return { color, scene, flipped, shapes: [sky, ...(scenes[scene]?.(pick) ?? [])] }
}
