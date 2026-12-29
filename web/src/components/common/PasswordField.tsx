import HideIcon from '@mui/icons-material/VisibilityOffOutlined'
import ShowIcon from '@mui/icons-material/VisibilityOutlined'
import IconButton from '@mui/material/IconButton'
import InputAdornment from '@mui/material/InputAdornment'
import TextField, { type TextFieldProps } from '@mui/material/TextField'
import { useState } from 'react'
import { useT } from '@/i18n'
import { iconSize } from '@/theme/tokens'

export interface PasswordFieldProps extends Omit<TextFieldProps, 'value' | 'onChange' | 'type' | 'slotProps'> {
  label: string
  value: string
  onValueChange: (value: string) => void
  autoComplete: 'current-password' | 'new-password'
}

export function PasswordField({ label, value, onValueChange, ...props }: PasswordFieldProps) {
  const t = useT()
  const [visible, setVisible] = useState(false)
  return (
    <TextField
      fullWidth
      required
      {...props}
      label={label}
      value={value}
      onChange={(event) => onValueChange(event.target.value)}
      type={visible ? 'text' : 'password'}
      slotProps={{
        htmlInput: { autoCapitalize: 'none', spellCheck: false },
        input: {
          endAdornment: (
            <InputAdornment position="end">
              <IconButton
                edge="end"
                aria-label={t(visible ? 'common.hideLabel' : 'common.showLabel', { label: label.toLowerCase() })}
                onClick={() => setVisible(!visible)}
              >
                {visible ? (
                  <HideIcon sx={{ fontSize: iconSize.small }} />
                ) : (
                  <ShowIcon sx={{ fontSize: iconSize.small }} />
                )}
              </IconButton>
            </InputAdornment>
          ),
        },
      }}
    />
  )
}
