import Fade from '@mui/material/Fade'
import { createTheme, type PaletteOptions } from '@mui/material/styles'
import type { SyntheticEvent } from 'react'
import { motion, noMotion } from './motion'
import { type ColorTokens, darkColors, fonts, layout, lightColors, radius, safeArea } from './tokens'

declare module '@mui/material/styles' {
  interface TypeBackground {
    elevated: string
  }
}

function palette(colors: ColorTokens): PaletteOptions {
  return {
    background: { default: colors.background, paper: colors.surface, elevated: colors.elevated },
    text: { primary: colors.text, secondary: colors.textMuted, disabled: colors.textDisabled },
    divider: colors.border,
    primary: { main: colors.primary, dark: colors.primaryHover, contrastText: colors.onPrimary },
    secondary: { main: colors.secondary, dark: colors.secondaryHover, contrastText: colors.onSecondary },
    success: { main: colors.secondary, dark: colors.secondaryHover, contrastText: colors.onSecondary },
    info: { main: colors.primary, dark: colors.primaryHover, contrastText: colors.onPrimary },
    warning: { main: colors.textMuted, contrastText: colors.background },
    error: { main: colors.danger, dark: colors.dangerHover, contrastText: colors.onDanger },
    action: {
      active: colors.textMuted,
      hover: colors.hover,
      selected: colors.selected,
      focus: colors.selected,
      disabled: colors.textDisabled,
      disabledBackground: colors.selected,
    },
  }
}

/** A closing menu focuses its field again, which only keyboard users need; their events have no click count. */
function dropFocusAfterPointer({ nativeEvent }: SyntheticEvent) {
  if (!(nativeEvent instanceof MouseEvent) || nativeEvent.detail === 0) return
  setTimeout(() => {
    const field = document.activeElement
    if (field instanceof HTMLElement && field.getAttribute('role') === 'combobox') field.blur()
  })
}

const floatingShadow = '0 4px 16px rgba(0, 0, 0, 0.12)'

export const theme = createTheme({
  cssVariables: { colorSchemeSelector: 'data-color-scheme', cssVarPrefix: 'pv' },
  colorSchemes: {
    light: { palette: palette(lightColors) },
    dark: { palette: palette(darkColors) },
  },
  shape: { borderRadius: radius.control },
  transitions: { duration: { standard: 200, enteringScreen: 160, leavingScreen: 120 } },
  typography: {
    fontFamily: fonts.text,
    h1: { fontSize: '1.5rem', fontWeight: 600, lineHeight: 1.3, letterSpacing: '-0.015em' },
    h2: { fontSize: '1.0625rem', fontWeight: 600, lineHeight: 1.4 },
    h3: { fontSize: '0.9375rem', fontWeight: 600, lineHeight: 1.4 },
    body1: { fontSize: '0.9375rem', lineHeight: 1.5 },
    body2: { fontSize: '0.875rem', lineHeight: 1.5 },
    caption: { fontSize: '0.8125rem', lineHeight: 1.45 },
    button: { fontWeight: 550, textTransform: 'none' },
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        'html, body, #root': { height: '100%' },
        // The mono font has a single weight, and the bold that browsers fake from it looks blurry.
        'code, pre': { fontFamily: fonts.mono, fontSize: '0.875rem', fontWeight: 400, fontSynthesis: 'none' },
        '.visually-hidden': {
          position: 'absolute',
          width: 1,
          height: 1,
          overflow: 'hidden',
          clipPath: 'inset(50%)',
          whiteSpace: 'nowrap',
        },
        // iOS zooms the page when a focused field is smaller than 16px, so this overrides every component.
        '@media (pointer: coarse)': {
          'input, textarea, select, [contenteditable]': { fontSize: 'max(16px, 1em) !important' },
        },
        '@media (prefers-reduced-motion: reduce)': { '*, *::before, *::after': noMotion },
        ':root[data-no-animations]': { '&, & *, & *::before, & *::after': noMotion },
      },
    },
    MuiAlert: {
      styleOverrides: { action: { paddingTop: 0, alignItems: 'center' } },
    },
    MuiButtonBase: {
      defaultProps: { disableRipple: true },
      styleOverrides: {
        root: ({ theme }) => ({
          '&.Mui-focusVisible': {
            outline: `2px solid ${theme.vars.palette.primary.main}`,
            outlineOffset: 2,
          },
        }),
      },
    },
    MuiButton: {
      defaultProps: { disableElevation: true },
      styleOverrides: {
        root: ({ theme }) => ({
          minHeight: 36,
          paddingInline: 16,
          ...motion.press,
          [theme.breakpoints.down('md')]: { minHeight: layout.touchTarget },
        }),
      },
      variants: [
        {
          props: { variant: 'outlined', color: 'inherit' },
          // Matches the frame of an input, because both often stand side by side.
          style: ({ theme }) => ({
            paddingBlock: 3,
            '&, &:hover, &.Mui-disabled': { borderWidth: 2 },
            '&:not(:hover, .Mui-disabled)': {
              borderColor: lightColors.controlBorder,
              ...theme.applyStyles('dark', { borderColor: darkColors.controlBorder }),
            },
          }),
        },
      ],
    },
    MuiIconButton: {
      styleOverrides: {
        root: ({ theme }) => ({
          borderRadius: radius.control,
          ...motion.press,
          [theme.breakpoints.down('md')]: {
            minWidth: layout.touchTarget,
            minHeight: layout.touchTarget,
          },
        }),
      },
    },
    MuiToggleButton: {
      styleOverrides: {
        root: ({ theme }) => ({
          paddingBlock: 6,
          paddingInline: 14,
          [theme.breakpoints.down('md')]: { minHeight: layout.touchTarget, paddingInline: 10 },
          '&.Mui-focusVisible': { outlineOffset: -2 },
        }),
      },
    },
    MuiListItemButton: {
      styleOverrides: {
        root: ({ theme }) => ({
          borderRadius: radius.control,
          [theme.breakpoints.down('md')]: { minHeight: layout.touchTarget },
          '&.Mui-focusVisible': { outlineOffset: -2 },
        }),
      },
    },
    MuiMenuItem: {
      styleOverrides: {
        root: ({ theme }) => ({
          minHeight: 36,
          fontSize: theme.typography.body2.fontSize,
          [theme.breakpoints.down('md')]: { minHeight: 48 },
          '&.Mui-focusVisible': { outlineOffset: -2 },
        }),
      },
    },
    MuiOutlinedInput: {
      styleOverrides: {
        root: ({ theme }) => ({
          '&:not(.Mui-focused, .Mui-error, .Mui-disabled):not(:hover) .MuiOutlinedInput-notchedOutline': {
            borderColor: lightColors.controlBorder,
            ...theme.applyStyles('dark', { borderColor: darkColors.controlBorder }),
          },
          // Rounded corners of a thinner line look jagged on screens with a low resolution.
          // The offset is half of what the 11px high legend is taller than the line, which keeps the frame inside the field.
          '& .MuiOutlinedInput-notchedOutline': { borderWidth: 2, top: -4.5 },
          '&.Mui-focused .MuiOutlinedInput-notchedOutline': { borderWidth: 3, top: -4 },
          // As high as a button.
          '&.MuiInputBase-sizeSmall': { height: 36, fontSize: theme.typography.body2.fontSize },
          [theme.breakpoints.down('md')]: { fontSize: '1rem', minHeight: layout.touchTarget },
        }),
      },
    },
    MuiInputBase: {
      styleOverrides: {
        input: ({ theme }) => ({
          '&::placeholder': { color: theme.vars.palette.text.secondary, opacity: 1 },
        }),
      },
    },
    MuiDrawer: { styleOverrides: { paper: { boxShadow: 'none' } } },
    MuiPaper: {
      defaultProps: { elevation: 0 },
      styleOverrides: { root: { backgroundImage: 'none' } },
    },
    MuiSelect: { defaultProps: { onClose: dropFocusAfterPointer } },
    // The default transition scales menus, and some browsers then measure and place them wrongly.
    MuiPopover: { defaultProps: { slots: { transition: Fade } } },
    MuiMenu: {
      defaultProps: { slots: { transition: Fade } },
      styleOverrides: {
        paper: ({ theme }) => ({
          minWidth: 200,
          backgroundColor: theme.vars.palette.background.elevated,
          border: `1px solid ${theme.vars.palette.divider}`,
          boxShadow: floatingShadow,
        }),
      },
    },
    MuiDialog: {
      styleOverrides: {
        paper: ({ theme }) => ({
          backgroundColor: theme.vars.palette.background.elevated,
          border: `1px solid ${theme.vars.palette.divider}`,
          boxShadow: floatingShadow,
        }),
        paperFullScreen: ({ theme }) => ({
          border: 0,
          backgroundColor: theme.vars.palette.background.paper,
          padding: `${safeArea.top} ${safeArea.right} ${safeArea.bottom} ${safeArea.left}`,
        }),
      },
    },
    MuiDialogTitle: { styleOverrides: { root: ({ theme }) => theme.typography.h2 } },
    MuiDialogActions: { styleOverrides: { root: { padding: '8px 24px 20px' } } },
    MuiTooltip: {
      // With the default strategy, a tooltip at the edge of the window can give the page scrollbars.
      defaultProps: { slotProps: { popper: { popperOptions: { strategy: 'fixed' } } } },
      styleOverrides: {
        tooltip: ({ theme }) => ({
          fontSize: theme.typography.caption.fontSize,
          backgroundColor: theme.vars.palette.text.primary,
          color: theme.vars.palette.background.default,
        }),
      },
    },
    MuiTableCell: {
      styleOverrides: { root: ({ theme }) => ({ borderColor: theme.vars.palette.divider }) },
    },
    MuiLink: { defaultProps: { underline: 'hover' } },
  },
})
