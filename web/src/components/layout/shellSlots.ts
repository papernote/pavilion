import { createContext, use } from 'react'

export interface ShellSlots {
  topBar: HTMLElement | null
  panel: HTMLElement | null
}

export const ShellSlotsContext = createContext<ShellSlots>({ topBar: null, panel: null })

export function useShellSlots() {
  return use(ShellSlotsContext)
}
