import MenuItem from '@mui/material/MenuItem'
import TextField from '@mui/material/TextField'

interface CompactSelectProps {
  /** Only read aloud, because the row around it shows the label. */
  label: string
  value: string
  options: readonly { value: string; label: string }[]
  onChange: (value: string) => void
  disabled?: boolean
  error?: boolean
}

export function CompactSelect({ label, value, options, onChange, disabled = false, error = false }: CompactSelectProps) {
  return (
    <TextField
      select
      size="small"
      value={value}
      disabled={disabled}
      error={error}
      onChange={(event) => onChange(event.target.value)}
      slotProps={{ select: { SelectDisplayProps: { 'aria-label': label } } }}
    >
      {options.map((option) => (
        <MenuItem key={option.value} value={option.value}>
          {option.label}
        </MenuItem>
      ))}
    </TextField>
  )
}
