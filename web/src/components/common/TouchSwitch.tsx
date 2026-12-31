import Switch from '@mui/material/Switch'

interface TouchSwitchProps {
  label: string
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
}

export function TouchSwitch({ label, checked, onChange, disabled = false }: TouchSwitchProps) {
  return (
    <Switch
      checked={checked}
      disabled={disabled}
      onChange={(_event, next) => onChange(next)}
      slotProps={{ input: { 'aria-label': label } }}
      // Grows the touch target to 44px without moving the switch away from the edge or growing its row.
      sx={{ width: 64, height: 44, p: '15px', mr: '-15px', my: '-4px', '& .MuiSwitch-switchBase': { p: '12px' } }}
    />
  )
}
