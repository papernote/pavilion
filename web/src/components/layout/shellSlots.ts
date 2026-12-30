import { createContext, use } from 'react'

interface ShellSlots {
  topBar: HTMLElement | null
  panel: HTMLElement | null
}

export const ShellSlotsContext = createContext<ShellSlots>({ topBar: null, panel: null })

export function useShellSlots() {
  return use(ShellSlotsContext)
}
