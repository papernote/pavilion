import CloseIcon from '@mui/icons-material/Close'
import SearchIcon from '@mui/icons-material/Search'
import IconButton from '@mui/material/IconButton'
import InputAdornment from '@mui/material/InputAdornment'
import OutlinedInput from '@mui/material/OutlinedInput'
import { useT } from '@/i18n'
import { iconSize } from '@/theme/tokens'

export interface SearchFieldProps {
  value: string
  onChange: (value: string) => void
  label: string
}

export function SearchField({ value, onChange, label }: SearchFieldProps) {
  const t = useT()
  return (
    <OutlinedInput
      size="small"
      fullWidth
      value={value}
      onChange={(event) => onChange(event.target.value)}
      onKeyDown={(event) => {
        if (event.key === 'Escape') onChange('')
      }}
      placeholder={label}
      inputProps={{ 'aria-label': label, enterKeyHint: 'search' }}
      startAdornment={
        <InputAdornment position="start">
          <SearchIcon sx={{ fontSize: iconSize.medium }} />
        </InputAdornment>
      }
      endAdornment={
        value && (
          <InputAdornment position="end">
            <IconButton aria-label={t('common.clearSearch')} edge="end" size="small" onClick={() => onChange('')}>
              <CloseIcon sx={{ fontSize: iconSize.small }} />
            </IconButton>
          </InputAdornment>
        )
      }
      sx={{
        bgcolor: 'action.hover',
        '& .MuiOutlinedInput-notchedOutline': { display: 'none' },
      }}
    />
  )
}
