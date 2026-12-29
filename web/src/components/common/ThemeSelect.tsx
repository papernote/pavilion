import DarkIcon from '@mui/icons-material/DarkModeOutlined'
import SystemIcon from '@mui/icons-material/DesktopWindowsOutlined'
import LightIcon from '@mui/icons-material/LightModeOutlined'
import ToggleButton from '@mui/material/ToggleButton'
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup'
import { useT } from '@/i18n'
import { iconSize } from '@/theme/tokens'
import { type ThemeMode, useThemeMode } from '@/theme/useThemeMode'
import { ActionMenuButton } from './ActionMenu'

const options = [
  { mode: 'light', label: 'common.themeLight', Icon: LightIcon },
  { mode: 'dark', label: 'common.themeDark', Icon: DarkIcon },
  { mode: 'system', label: 'common.themeSystem', Icon: SystemIcon },
] as const

export function ThemeSelect() {
  const t = useT()
  const { mode, setMode } = useThemeMode()
  return (
    <ToggleButtonGroup
      exclusive
      size="small"
      aria-label={t('common.theme')}
      value={mode}
      onChange={(_event, next: ThemeMode | null) => {
        if (next) setMode(next)
      }}
    >
      {options.map(({ mode: value, label, Icon }) => (
        <ToggleButton key={value} value={value} sx={{ gap: 1 }}>
          <Icon sx={{ fontSize: iconSize.small }} />
          {t(label)}
        </ToggleButton>
      ))}
    </ToggleButtonGroup>
  )
}

export function ThemeMenuButton() {
  const t = useT()
  const { mode, resolved, setMode } = useThemeMode()
  return (
    <ActionMenuButton
      label={t('common.theme')}
      icon={resolved === 'dark' ? <DarkIcon /> : <LightIcon />}
      actions={options.map(({ mode: value, label, Icon }) => ({
        id: value,
        label: t(label),
        icon: <Icon sx={{ fontSize: iconSize.medium }} />,
        selected: value === mode,
        onSelect: () => setMode(value),
      }))}
    />
  )
}
