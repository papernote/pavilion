import type { ReactNode } from 'react'
import { SettingRow } from './SectionCard'
import { TouchSwitch } from './TouchSwitch'

interface SwitchRowProps {
  label: string
  description?: ReactNode
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
}

export const SwitchRow = ({ label, description, ...control }: SwitchRowProps) => (
  <SettingRow label={label} description={description} control={<TouchSwitch label={label} {...control} />} />
)
