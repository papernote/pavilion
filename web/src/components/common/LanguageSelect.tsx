import LanguageIcon from '@mui/icons-material/Language'
import MenuItem from '@mui/material/MenuItem'
import Select from '@mui/material/Select'
import { hasLocaleChoice, setLocale, useActiveLocale } from '@/i18n'
import { locales } from '@/i18n/registry'
import { ActionMenuButton } from './ActionMenu'
import { useNotify } from './notifications'

function useLocaleChoice() {
  const { locale, t } = useActiveLocale()
  const notify = useNotify()
  const options = Object.entries(locales)
  const choose = (next: string) => {
    setLocale(next).catch(() => notify({ message: t('errors.languageNotLoaded'), severity: 'error' }))
  }
  return { locale, options, choose, t }
}

export function LanguageSelect() {
  const { locale, options, choose, t } = useLocaleChoice()
  return (
    <Select
      size="small"
      value={locale}
      onChange={(event) => choose(event.target.value)}
      inputProps={{ 'aria-label': t('common.language') }}
    >
      {options.map(([value, { name }]) => (
        <MenuItem key={value} value={value} lang={value}>
          {name}
        </MenuItem>
      ))}
    </Select>
  )
}

/** For pages without settings; hidden while there is only one language. */
export function LanguageMenuButton() {
  const { locale, options, choose, t } = useLocaleChoice()
  if (!hasLocaleChoice()) return null
  return (
    <ActionMenuButton
      label={t('common.language')}
      icon={<LanguageIcon />}
      actions={options.map(([value, { name }]) => ({
        id: value,
        label: name,
        selected: value === locale,
        onSelect: () => choose(value),
      }))}
    />
  )
}
