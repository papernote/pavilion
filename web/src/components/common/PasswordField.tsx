import RandomIcon from '@mui/icons-material/CasinoOutlined'
import HideIcon from '@mui/icons-material/VisibilityOffOutlined'
import ShowIcon from '@mui/icons-material/VisibilityOutlined'
import IconButton from '@mui/material/IconButton'
import InputAdornment from '@mui/material/InputAdornment'
import TextField, { type TextFieldProps } from '@mui/material/TextField'
import Tooltip from '@mui/material/Tooltip'
import { useState } from 'react'
import { useT } from '@/i18n'
import { iconSize } from '@/theme/tokens'

interface PasswordFieldProps extends Omit<TextFieldProps, 'value' | 'onChange' | 'type' | 'slotProps'> {
  label: string
  value: string
  onValueChange: (value: string) => void
  autoComplete: 'current-password' | 'new-password'
  /** Adds a button that fills in a random password and shows it. */
  generate?: () => string
}

export function PasswordField({ label, value, onValueChange, generate, ...props }: PasswordFieldProps) {
  const t = useT()
  const [visible, setVisible] = useState(false)
  const fill = (create: () => string) => {
    onValueChange(create())
    setVisible(true)
  }
  return (
    <TextField
      fullWidth
      required
      {...props}
      {...(props.size === 'small' ? { placeholder: label } : { label })}
      value={value}
      onChange={(event) => onValueChange(event.target.value)}
      type={visible ? 'text' : 'password'}
      slotProps={{
        htmlInput: { autoCapitalize: 'none', spellCheck: false, ...(props.size === 'small' && { 'aria-label': label }) },
        input: {
          endAdornment: (
            <InputAdornment position="end">
              {generate && (
                <Tooltip title={t('common.randomPassword')}>
                  <IconButton aria-label={t('common.randomPassword')} disabled={props.disabled ?? false} onClick={() => fill(generate)}>
                    <RandomIcon sx={{ fontSize: iconSize.small }} />
                  </IconButton>
                </Tooltip>
              )}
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
