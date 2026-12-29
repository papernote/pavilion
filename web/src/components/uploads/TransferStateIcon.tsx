import DoneIcon from '@mui/icons-material/CheckRounded'
import DownIcon from '@mui/icons-material/ArrowDownwardRounded'
import ErrorIcon from '@mui/icons-material/PriorityHighRounded'
import SkippedIcon from '@mui/icons-material/RemoveRounded'
import BothIcon from '@mui/icons-material/SwapVertRounded'
import UpIcon from '@mui/icons-material/ArrowUpwardRounded'
import type { TransferDirection, TransferState } from '@/features/transfers/transfers'
import { motion } from '@/theme/motion'

const directions = { up: UpIcon, down: DownIcon, both: BothIcon }
const ends = { done: DoneIcon, attention: ErrorIcon, skipped: SkippedIcon }
const colors = { active: 'primary.main', waiting: 'text.secondary', done: 'success.main', attention: 'error.main', skipped: 'text.secondary' }

export interface TransferStateIconProps {
  state: TransferState
  direction: TransferDirection
  size: number
  color?: string
}

export function TransferStateIcon({ state, direction, size, color = colors[state] }: TransferStateIconProps) {
  const Icon = state === 'active' || state === 'waiting' ? directions[direction] : ends[state]
  return <Icon key={state} aria-hidden sx={{ fontSize: size, flexShrink: 0, color, ...(state === 'done' && motion.pop) }} />
}
