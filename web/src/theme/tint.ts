import type { Theme } from '@mui/material/styles'

/** The background of the selected navigation item, for other places that mark the current page. */
export const selectedTint = (theme: Theme) => {
  const { primary, action } = (theme.vars ?? theme).palette
  return theme.alpha(primary.main, action.selectedOpacity)
}
