import { createContext, use } from 'react'

export interface Notification {
  message: string
  severity?: 'success' | 'info' | 'error'
  action?: { label: string; onSelect: () => void }
  /** Waits until the user closes it, for messages that can appear while nobody is looking. */
  stays?: boolean
}

export type Notify = (notification: Notification | string) => void

export const NotificationContext = createContext<Notify | null>(null)

export function useNotify() {
  const notify = use(NotificationContext)
  if (!notify) throw new Error('useNotify needs a NotificationProvider')
  return notify
}
