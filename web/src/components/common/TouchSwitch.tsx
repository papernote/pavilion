import Switch from '@mui/material/Switch'

export interface TouchSwitchProps {
  label: string
  checked: boolean
  onChange: (checked: boolean) => void
}

export function TouchSwitch({ label, checked, onChange }: TouchSwitchProps) {
  return (
    <Switch
      checked={checked}
      onChange={(_event, next) => onChange(next)}
      slotProps={{ input: { 'aria-label': label } }}
      // Grows the touch target to 44px, with enough room around it for the whole hover circle.
      sx={{ width: 64, height: 44, p: '15px', '& .MuiSwitch-switchBase': { p: '12px' } }}
    />
  )
}
