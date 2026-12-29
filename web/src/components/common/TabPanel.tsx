import Box from '@mui/material/Box'
import { type ReactNode, useCallback, useEffect, useLayoutEffect, useReducer, useRef, useState } from 'react'
import { LOADING_DELAY, LoadingGateContext, type TrackLoading } from './loadingGate'

interface PanelProps {
  id: string
  tabId: string
  hidden: boolean
  maxWidth: number | undefined
  onReady: () => void
  children: ReactNode
}

function Panel({ id, tabId, hidden, maxWidth, onReady, children }: PanelProps) {
  const loading = useRef(0)
  const [, update] = useReducer((count: number) => count + 1, 0)
  const track = useCallback<TrackLoading>(() => {
    loading.current++
    return () => {
      loading.current--
      update()
    }
  }, [])

  // Placeholders inside report before this runs, because effects of children come first.
  useLayoutEffect(() => {
    if (hidden && loading.current === 0) onReady()
  })

  useEffect(() => {
    if (!hidden) return
    const timer = setTimeout(onReady, LOADING_DELAY)
    return () => clearTimeout(timer)
  }, [hidden, onReady])

  return (
    <Box role="tabpanel" id={id} aria-labelledby={tabId} hidden={hidden} sx={{ maxWidth }}>
      <LoadingGateContext value={track}>{children}</LoadingGateContext>
    </Box>
  )
}

export interface TabPanelProps<T extends string> {
  /** The selected tab. */
  value: T
  /** Tabs need the id `{name}-tab-{value}` and control `{name}-panel-{value}`. */
  name: string
  maxWidth?: number
  children: (value: T) => ReactNode
}

/** Keeps the previous tab on screen until the selected one has loaded, so that switching does not flicker. */
export function TabPanel<T extends string>({ value, name, maxWidth, children }: TabPanelProps<T>) {
  const [shown, setShown] = useState(value)
  const showSelected = useCallback(() => setShown(value), [value])
  return [...new Set([shown, value])].map((tab) => (
    <Panel key={tab} id={`${name}-panel-${tab}`} tabId={`${name}-tab-${tab}`} hidden={tab !== shown} maxWidth={maxWidth} onReady={showSelected}>
      {children(tab)}
    </Panel>
  ))
}
