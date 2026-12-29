import MenuItem from '@mui/material/MenuItem'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import { type Expiry, expiryOptions } from '@/features/sharing/expiry'
import { useT } from '@/i18n'

export interface ExpiryFieldProps {
  value: Expiry
  onChange: (value: Expiry) => void
  /** 0 means no limit. */
  maxDays?: number
  problem?: string | null
}

export function ExpiryField({ value, onChange, maxDays = 0, problem }: ExpiryFieldProps) {
  const t = useT()
  return (
    <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
      <TextField
        select
        fullWidth
        label={t('sharing.expiryLabel')}
        value={value.choice}
        onChange={(event) => onChange({ ...value, choice: event.target.value })}
      >
        {expiryOptions(maxDays).map((option) => (
          <MenuItem key={option.value} value={option.value}>
            {option.label}
          </MenuItem>
        ))}
      </TextField>
      {value.choice === 'date' && (
        <TextField
          type="date"
          fullWidth
          required
          label={t('sharing.expiryDate')}
          value={value.date}
          onChange={(event) => onChange({ ...value, date: event.target.value })}
          error={Boolean(problem)}
          helperText={problem ?? t('sharing.expiryDateHint')}
          slotProps={{ inputLabel: { shrink: true } }}
        />
      )}
    </Stack>
  )
}
