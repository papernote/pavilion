import { createContext, use, useLayoutEffect } from 'react'

/** Reports a placeholder that is shown; the returned function reports that it is gone. */
export type TrackLoading = () => () => void

export const LoadingGateContext = createContext<TrackLoading | null>(null)

/** How long content may load before a placeholder appears. */
export const LOADING_DELAY = 150

export function useReportLoading() {
  const track = use(LoadingGateContext)
  useLayoutEffect(() => track?.(), [track])
}
