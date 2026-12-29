import TextField, { type TextFieldProps } from '@mui/material/TextField'
import { useT } from '@/i18n'
import { TOTP_CODE_LENGTH } from '@/services/auth/totp'

export interface TotpFieldProps extends Omit<TextFieldProps, 'label' | 'value' | 'onChange' | 'slotProps'> {
  value: string
  onValueChange: (value: string) => void
}

/** Takes the code of an authenticator app; pasted spaces are removed. */
export function TotpField({ value, onValueChange, ...props }: TotpFieldProps) {
  const t = useT()
  return (
    <TextField
      fullWidth
      required
      {...props}
      label={t('common.totpCode')}
      value={value}
      onChange={(event) => onValueChange(event.target.value.replace(/\D/g, '').slice(0, TOTP_CODE_LENGTH))}
      slotProps={{ htmlInput: { inputMode: 'numeric', autoComplete: 'one-time-code', spellCheck: false } }}
    />
  )
}
