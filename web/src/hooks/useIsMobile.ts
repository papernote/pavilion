import type { Theme } from '@mui/material/styles'
import useMediaQuery from '@mui/material/useMediaQuery'

export function useIsMobile() {
  return useMediaQuery((theme: Theme) => theme.breakpoints.down('md'), { noSsr: true })
}
