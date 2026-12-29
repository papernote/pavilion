export const lightColors = {
  background: '#f7f7f7',
  surface: '#ffffff',
  elevated: '#ffffff',
  text: '#0c0c0c',
  textMuted: '#5c5c5c',
  textDisabled: '#8a8a8a',
  border: 'rgba(12, 12, 12, 0.06)',
  controlBorder: '#858585',
  primary: '#636940',
  primaryHover: '#4f5433',
  onPrimary: '#ffffff',
  secondary: '#59a96a',
  secondaryHover: '#6bb67b',
  onSecondary: '#0c0c0c',
  danger: '#a03a32',
  dangerHover: '#842f28',
  onDanger: '#ffffff',
  hover: 'rgba(12, 12, 12, 0.04)',
  selected: 'rgba(12, 12, 12, 0.07)',
} as const

export const darkColors = {
  background: '#0c0c0c',
  surface: '#171717',
  elevated: '#202020',
  text: '#f7f7f7',
  textMuted: '#a8a8a8',
  textDisabled: '#707070',
  border: 'rgba(247, 247, 247, 0.05)',
  controlBorder: '#757575',
  primary: '#858c59',
  primaryHover: '#989f6c',
  onPrimary: '#0c0c0c',
  secondary: '#59a96a',
  secondaryHover: '#6bb67b',
  onSecondary: '#0c0c0c',
  danger: '#df8a80',
  dangerHover: '#e79e95',
  onDanger: '#0c0c0c',
  hover: 'rgba(247, 247, 247, 0.05)',
  selected: 'rgba(247, 247, 247, 0.09)',
} as const

/** Muted like the primary color, in the same order in both schemes: olive, green, teal, slate, plum, clay and ochre. */
export const avatarColors = {
  light: ['#636940', '#3f7f4d', '#3f7570', '#4d6a82', '#775a78', '#965a41', '#876a26'],
  dark: ['#858c59', '#59a96a', '#5fa39b', '#7796b3', '#a583a6', '#c08468', '#b8974a'],
} as const

export type ColorTokens = { [K in keyof typeof lightColors]: string }

export const layout = {
  sidebarWidth: 232,
  sidebarCollapsedWidth: 72,
  topBarHeight: 64,
  mobileTopBarHeight: 56,
  bottomNavHeight: 56,
  rightPanelWidth: 360,
  contentMaxWidth: 1440,
  touchTarget: 44,
} as const

/** Space taken by notches, rounded corners and the home indicator; zero in ordinary windows. */
export const safeArea = {
  top: 'env(safe-area-inset-top, 0px)',
  right: 'env(safe-area-inset-right, 0px)',
  bottom: 'env(safe-area-inset-bottom, 0px)',
  left: 'env(safe-area-inset-left, 0px)',
} as const

export const fonts = { text: "'Mako', sans-serif", mono: "'Oxygen Mono', monospace" } as const

export const radius = { control: 8, surface: 12, sheet: 16 } as const

/** A surface with a thin frame around rows; `clip` keeps sticky children working. */
export const frame = {
  border: 1,
  borderColor: 'divider',
  borderRadius: `${radius.surface}px`,
  bgcolor: 'background.paper',
  overflow: 'clip',
} as const

export const iconSize = { small: 18, medium: 22, large: 40 } as const
