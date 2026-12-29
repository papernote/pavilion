import { createContext, use } from 'react'
import type { ServerStatus, Session, User } from '@/services/api/types'
import type { SignIn } from '@/services/auth/registration'
import type { LockReason } from '@/services/auth/unlock'

export type SessionUser = User

export type SessionState =
  | { status: 'loading' }
  /** The server could not be asked at start. */
  | { status: 'error'; message: string; offline: boolean }
  | {
      status: 'unauthenticated'
      server?: ServerStatus | undefined
      /** An open session ended without the user signing out here. */
      ended?: boolean
      /** The files are locked here, but the server has not ended the session yet. */
      signOut?: 'pending' | 'failed'
    }
  | { status: 'locked'; user: SessionUser; reason: LockReason }
  | { status: 'authenticated'; user: SessionUser }

export interface SessionActions {
  /** Takes over the session returned by sign-in, registration or recovery. */
  openSession: (session: Session, password?: SignIn['password']) => Promise<void>
  /** Reads the session again, for example to update used_bytes. */
  refresh: () => Promise<void>
  /** Locks at once; a failed request shows up in the state. */
  signOut: () => Promise<void>
  /** Also registers this browser, so that it opens without the password next time. */
  unlockWithPassword: (password: string) => Promise<void>
}

export interface SessionContextValue extends SessionActions {
  state: SessionState
}

export const SessionContext = createContext<SessionContextValue | null>(null)

export function useSession() {
  const session = use(SessionContext)
  if (!session) throw new Error('useSession needs a SessionContext')
  return session
}

export function useCurrentUser() {
  const { state } = useSession()
  if (state.status !== 'authenticated') throw new Error('useCurrentUser needs an authenticated session')
  return state.user
}
