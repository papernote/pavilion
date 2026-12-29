import { api, ApiError, onAccessLost, setCsrfToken } from '@/services/api/client'
import type { ServerStatus, Session } from '@/services/api/types'
import { describeError, WrongAccountError } from '@/services/auth/errors'
import { isRejectedCredential, provePassword, type SignIn } from '@/services/auth/registration'
import { unlock } from '@/services/auth/unlock'
import { equalBytes, fromBase64Url } from '@/services/crypto'
import { onVaultChange, peekVault, setVault, type Vault } from '@/services/vault/session'
import type { SessionActions, SessionState } from './session'

const CHANNEL = 'pavilion-session'
const SIGN_OUT = 'sign-out'

/** Another tab has replaced the session, so the cookie belongs to a newer one. */
const isReplaced = (error: unknown) => error instanceof ApiError && error.code === 'csrf'

export class SessionController implements SessionActions {
  private state: SessionState = { status: 'loading' }
  private session: Session | null = null
  /** Outlives an ended session, so that only a sign-in here can open another account. */
  private userId: string | null = null
  /** Set from the click until the server has ended the session, so nothing can unlock in between. */
  private signingOut = false
  /** Set while no private page is open, so that no late result can unlock behind a public page. */
  private stopped = false
  private reloading = new AbortController()
  private queue: Promise<unknown> = Promise.resolve()
  private refreshing: Promise<void> | null = null
  private channel: BroadcastChannel | null = null
  private committing = false
  private readonly listeners = new Set<() => void>()

  readonly getState = () => this.state

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  readonly start = (): (() => void) => {
    this.stopped = false
    const background = () => void this.refresh().catch(() => undefined)
    const stopListening = onAccessLost(background)
    if (typeof BroadcastChannel !== 'undefined') {
      this.channel = new BroadcastChannel(CHANNEL)
      this.channel.onmessage = ({ data }) => {
        if (data === SIGN_OUT) void this.endSession()
        else background()
      }
    }
    // Only a rotation replaces the vault from outside, and other tabs then hold an outdated key.
    const stopWatching = onVaultChange(() => {
      if (!this.committing && peekVault()) this.announce()
    })
    const retry = () => {
      if (this.state.status === 'error') background()
    }
    window.addEventListener('online', retry)
    background()
    return () => {
      window.removeEventListener('online', retry)
      stopListening()
      stopWatching()
      this.channel?.close()
      this.channel = null
      this.session = null
      this.commit({ status: 'loading' }, null)
      this.stopped = true
      this.reloading.abort()
    }
  }

  readonly openSession = (session: Session, password?: SignIn['password']) =>
    this.enqueue(async () => {
      this.signingOut = false
      this.userId = session.user.id
      try {
        await this.apply(session, password)
      } finally {
        this.announce()
      }
    })

  readonly refresh = (): Promise<void> => {
    this.refreshing ??= this.enqueue(() => {
      this.refreshing = null
      return this.reload()
    })
    return this.refreshing
  }

  readonly signOut = (): Promise<void> => {
    // Other tabs lock and end the session as well, in case this tab closes before the answer.
    this.channel?.postMessage(SIGN_OUT)
    return this.endSession(true)
  }

  private endSession(requestedHere = false): Promise<void> {
    if (this.state.status === 'unauthenticated' && !this.state.signOut) return Promise.resolve()
    this.signingOut = true
    this.commit({ status: 'unauthenticated', signOut: 'pending' }, null)
    this.reloading.abort()
    return this.enqueue(async () => {
      try {
        await this.logOut(requestedHere)
      } catch (error) {
        if (!isRejectedCredential(error)) {
          this.commit({ status: 'unauthenticated', signOut: 'failed' }, null)
          return
        }
      }
      this.userId = null
      await this.leave(false)
      this.announce()
    })
  }

  private async logOut(requestedHere: boolean): Promise<void> {
    const send = () => api.post('/auth/logout', undefined, { credentialCheck: true })
    try {
      await send()
    } catch (error) {
      if (!isReplaced(error)) throw error
      // A late request from another tab must not end a sign-in that came after it.
      if (!requestedHere) return
      const session = await api.get<Session>('/session', { credentialCheck: true })
      if (this.isForeign(session)) return
      setCsrfToken(session.csrf_token)
      await send()
    }
  }

  readonly unlockWithPassword = (password: string) =>
    this.enqueue(async () => {
      if (this.state.status !== 'locked') return
      const signIn = await provePassword(this.state.user.username, password)
      if (this.isForeign(signIn.session)) {
        await this.leave(true, signIn.session.csrf_token)
        throw new WrongAccountError()
      }
      await this.apply(signIn.session, signIn.password)
      this.announce()
    })

  // Tasks run one after another, so a slow refresh can never overwrite a later sign-in.
  private enqueue<T>(task: () => Promise<T>): Promise<T> {
    const result = this.queue.then(task)
    this.queue = result.catch(() => undefined)
    return result
  }

  private announce() {
    this.channel?.postMessage(null)
  }

  // Both stores change in one tick, so no component renders with a vault that is already gone.
  private commit(state: SessionState, vault: Vault | null) {
    if (this.stopped || (this.signingOut && state.status !== 'unauthenticated')) return
    this.state = state
    this.committing = true
    setVault(vault)
    this.committing = false
    this.listeners.forEach((listener) => listener())
  }

  private take(session: Session) {
    this.session = session
    this.userId = session.user.id
    setCsrfToken(session.csrf_token)
  }

  private async reload(): Promise<void> {
    if (this.stopped || this.signingOut) return
    this.reloading = new AbortController()
    const { signal } = this.reloading
    let session: Session
    try {
      session = await api.get<Session>('/session', { credentialCheck: true, signal })
    } catch (error) {
      if (signal.aborted) return
      if (isRejectedCredential(error)) return this.leave(this.session !== null)
      if (this.state.status === 'loading' || this.state.status === 'error') {
        this.fail(error)
      }
      throw error
    }
    if (signal.aborted) return
    if (this.isForeign(session)) return this.leave(true, session.csrf_token)
    await this.apply(session)
  }

  private readonly isForeign = ({ user }: Session) => this.userId !== null && this.userId !== user.id

  /** The token is needed to sign in while the cookie still belongs to a refused session. */
  private async leave(sessionEnded: boolean, csrfToken: string | null = null): Promise<void> {
    const ended = sessionEnded || (this.state.status === 'unauthenticated' && this.state.ended === true)
    this.session = null
    this.signingOut = false
    setCsrfToken(csrfToken)
    if (this.state.status !== 'loading' && this.state.status !== 'error') {
      const { server } = this.state.status === 'unauthenticated' ? this.state : { server: undefined }
      this.commit({ status: 'unauthenticated', server, ended }, null)
    }
    try {
      const server = await api.get<ServerStatus>('/status')
      this.commit({ status: 'unauthenticated', server, ended }, null)
    } catch (error) {
      if (this.state.status === 'unauthenticated') return
      this.fail(error)
    }
  }

  private fail(error: unknown) {
    const offline = error instanceof ApiError && error.code === 'network'
    this.commit({ status: 'error', message: describeError(error), offline }, null)
  }

  private isStillOpen(session: Session): boolean {
    const vault = peekVault()
    return (
      vault !== null &&
      this.state.status === 'authenticated' &&
      this.state.user.username === session.user.username &&
      session.device !== null &&
      session.user.id === vault.userId &&
      session.vault?.version === vault.vaultVersion &&
      equalBytes(fromBase64Url(session.account_public_key), vault.accountPublicKey)
    )
  }

  private async apply(session: Session, password?: SignIn['password']): Promise<void> {
    this.take(session)
    const { user } = session
    if (this.isStillOpen(session)) {
      this.commit({ status: 'authenticated', user }, peekVault())
      return
    }
    const result = await unlock(session, password)
    if (result.kind === 'unlocked') this.commit({ status: 'authenticated', user }, result.vault)
    else this.commit({ status: 'locked', user, reason: result.reason }, null)
  }
}
