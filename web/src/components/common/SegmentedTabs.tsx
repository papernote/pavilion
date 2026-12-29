import Tab from '@mui/material/Tab'
import Tabs from '@mui/material/Tabs'
import { motion } from '@/theme/motion'
import { layout, radius } from '@/theme/tokens'

export interface SegmentedTabsProps<T extends string> {
  value: T
  onChange: (value: T) => void
  label: string
  /** The name of the matching TabPanel. */
  name: string
  tabs: readonly { value: T; label: string }[]
}

/** A compact switch between a few views, for use with TabPanel. */
export function SegmentedTabs<T extends string>({ value, onChange, label, name, tabs }: SegmentedTabsProps<T>) {
  return (
    <Tabs
      value={value}
      onChange={(_event, next: T) => onChange(next)}
      aria-label={label}
      sx={{
        minHeight: 0,
        p: 0.5,
        borderRadius: `${radius.surface}px`,
        bgcolor: 'action.hover',
        '& .MuiTabs-indicator': { display: 'none' },
        '& .MuiTab-root': {
          minHeight: { xs: layout.touchTarget, md: 32 },
          px: 2,
          py: 0.5,
          borderRadius: `${radius.control}px`,
          ...motion.colors,
          '&:hover': { color: 'text.primary' },
          '&.Mui-selected': { color: 'text.primary', bgcolor: 'background.elevated' },
          '&.Mui-focusVisible': { outlineOffset: -2 },
        },
      }}
    >
      {tabs.map((tab) => (
        <Tab key={tab.value} value={tab.value} label={tab.label} id={`${name}-tab-${tab.value}`} aria-controls={`${name}-panel-${tab.value}`} />
      ))}
    </Tabs>
  )
}
