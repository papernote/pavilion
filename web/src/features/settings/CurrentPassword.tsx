import { PasswordField } from '@/components/common/PasswordField'
import { useT } from '@/i18n'

interface CurrentPasswordProps {
  value: string
  onChange: (value: string) => void
  disabled: boolean
  autoFocus?: boolean
}

export function CurrentPassword({ value, onChange, disabled, autoFocus = true }: CurrentPasswordProps) {
  const t = useT()
  return (
    <PasswordField
      label={t('settings.currentPassword')}
      autoComplete="current-password"
      autoFocus={autoFocus}
      value={value}
      disabled={disabled}
      onValueChange={onChange}
    />
  )
}
