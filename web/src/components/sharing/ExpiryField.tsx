import MenuItem from '@mui/material/MenuItem'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import { CompactSelect } from '@/components/common/CompactSelect'
import { SettingRow } from '@/components/common/SectionCard'
import { type Expiry, expiryOptions } from '@/features/sharing/expiry'
import { useT } from '@/i18n'

interface ExpiryFieldProps {
  value: Expiry
  onChange: (value: Expiry) => void
  /** 0 means no limit. */
  maxDays?: number
  problem?: string | null
}

/** For forms made of large fields. */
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

/** For lists of compact options. */
export function ExpiryRows({ value, onChange, maxDays = 0, problem, disabled = false }: ExpiryFieldProps & { disabled?: boolean }) {
  const t = useT()
  return (
    <>
      <SettingRow
        label={t('sharing.expiryLabel')}
        control={
          <CompactSelect
            label={t('sharing.expiryLabel')}
            value={value.choice}
            options={expiryOptions(maxDays)}
            disabled={disabled}
            onChange={(choice) => onChange({ ...value, choice })}
          />
        }
      />
      {value.choice === 'date' && (
        <SettingRow
          label={t('sharing.expiryDate')}
          description={problem ?? t('sharing.expiryDateHint')}
          control={
            <TextField
              type="date"
              size="small"
              value={value.date}
              disabled={disabled}
              onChange={(event) => onChange({ ...value, date: event.target.value })}
              error={Boolean(problem)}
              slotProps={{ htmlInput: { 'aria-label': t('sharing.expiryDate') } }}
            />
          }
        />
      )}
    </>
  )
}
