import Alert from '@mui/material/Alert'
import { PasswordField } from '@/components/common/PasswordField'
import { useT } from '@/i18n'
import type { NewPassword } from './newPassword'

interface NewPasswordFieldsProps {
  value: NewPassword
  label?: string
  disabled?: boolean
  autoFocus?: boolean
}

export function NewPasswordFields({ value, label, disabled = false, autoFocus }: NewPasswordFieldsProps) {
  const t = useT()
  return (
    <>
      <PasswordField
        label={label ?? t('common.password')}
        autoComplete="new-password"
        autoFocus={autoFocus ?? false}
        disabled={disabled}
        value={value.password}
        onValueChange={value.setPassword}
        error={value.problem !== null}
        helperText={value.problem ?? t('auth.passwordHint')}
      />
      <PasswordField
        label={t('auth.repeatPassword')}
        autoComplete="new-password"
        disabled={disabled}
        value={value.repeated}
        onValueChange={value.setRepeated}
        error={value.mismatch}
        helperText={value.mismatch ? t('auth.passwordMismatch') : undefined}
      />
      {value.unusual && (
        <Alert severity="warning" variant="outlined">
          {t('auth.passwordUnusual')}
        </Alert>
      )}
    </>
  )
}
