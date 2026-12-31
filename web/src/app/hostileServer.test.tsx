import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createMemoryRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import { beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { api } from '@/services/api/client'
import type { Session } from '@/services/api/types'
import { prepareRotation, sendRotation } from '@/services/auth/credentials'
import { ChangeNotAppliedError, isNotApplied, WrongAccountError } from '@/services/auth/errors'
import { signInWithPasskey } from '@/services/auth/passkeys'
import { finishRecovery, prepareRecovery, resolveRecovery, startRecovery } from '@/services/auth/recovery'
import { prepareRegistration, register, signInWithPassword } from '@/services/auth/registration'
import {
  createAccountKey,
  equalBytes,
  fromBase64Url,
  fromHex,
  generateVaultKey,
  PinnedKeyMismatchError,
  resealAccountKey,
  sealVaultKeyForDevice,
  toBase64Url,
} from '@/services/crypto'
import { getVault, onVaultChange, peekVault, setVault } from '@/services/vault/session'
import { FakeServer } from '@/test/fakeServer'
import { renderUi } from '@/test/utils'
import { routes } from './routes'
import { SessionProvider } from './SessionProvider'

const PASSWORD = 'correct horse battery'
const WAIT = { timeout: 15_000 }
let server: FakeServer

beforeEach(() => {
  server = new FakeServer().install()
})

type Honest = () => Promise<Response>

/** Puts a hostile or unreliable layer in front of the honest server. */
function intercept(answer: (path: string, honest: Honest, init: RequestInit) => Promise<Response>) {
  server.install()
  const inner = fetch as unknown as (url: string, init: RequestInit) => Promise<Response>
  vi.stubGlobal('fetch', (url: string, init: RequestInit) =>
    answer(url.replace('/api/v1', ''), () => inner(url, init), init),
  )
}

const failure = (status: number, code: string, message = code) => Response.json({ error: { code, message } }, { status })
const readSession = async (honest: Honest) => (await (await honest()).json()) as Session

/** With the envelope that the honest server keeps back, because a hostile one can always send it. */
async function currentSession(): Promise<Session> {
  const session = await api.get<Session>('/session')
  const account = server.users.get(session.user.id)
  if (session.vault && account) session.vault.password_envelope = account.register.vault_password_envelope
  return session
}

function newGate() {
  let open!: () => void
  const promise = new Promise<void>((resolve) => (open = resolve))
  return { promise, open }
}

async function signUp(username = 'ada', password = PASSWORD) {
  const controller = await server.open()
  const prepared = await prepareRegistration(password)
  await controller.openSession(await register(prepared, { username }))
  return { controller, recoveryKey: prepared.recoveryKey, userId: prepared.body.user_id }
}

function show(path: string) {
  renderUi(
    <SessionProvider>
      <RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />
    </SessionProvider>,
  )
}

describe('a forged vault', () => {
  /** Replaces the account key and everything that can be sealed without the password. */
  async function forge(userId: string) {
    const evil = generateVaultKey()
    const { account, envelope } = await createAccountKey(evil, userId)
    return async (honest: Honest) => {
      const session = await readSession(honest)
      const { device, vault } = session
      session.account_public_key = toBase64Url(account.publicKey)
      if (vault) vault.account_private_envelope = toBase64Url(envelope)
      if (vault && device) {
        const scope = { userId, deviceId: device.id, vaultVersion: 1 }
        const sealed = await sealVaultKeyForDevice(account, fromBase64Url(device.public_key), evil, scope)
        vault.device_envelope = toBase64Url(sealed)
      }
      return Response.json(session)
    }
  }

  it('locks a browser that knows the account key, until the honest one is back', async () => {
    const { controller, userId } = await signUp()
    const forged = await forge(userId)
    intercept((path, honest) => (path === '/session' ? forged(honest) : honest()))
    for (const browser of [controller, await server.open()]) {
      await browser.refresh()
      expect(browser.getState()).toMatchObject({ status: 'locked', reason: 'key-changed' })
      expect(peekVault()).toBeNull()
    }
    server.install()
    await controller.refresh()
    expect(controller.getState().status).toBe('authenticated')
  })

  it('is not opened by a new browser, which registers and pins nothing', async () => {
    const { userId } = await signUp()
    const forged = await forge(userId)
    const browser = server.newBrowser()
    const phone = await server.open(browser)
    intercept((path, honest) => (path === '/auth/login' || path === '/vault/unlock' ? forged(honest) : honest()))
    const { session, password } = await signInWithPassword('ada', PASSWORD)
    await phone.openSession(session, password)
    expect(phone.getState()).toMatchObject({ status: 'locked', reason: 'damaged' })
    await phone.openSession({ ...session, vault: null })
    expect(phone.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    await phone.unlockWithPassword(PASSWORD)
    expect(phone.getState()).toMatchObject({ status: 'locked', reason: 'damaged' })
    expect(peekVault()).toBeNull()
    expect(server.sent('/devices')).toBeUndefined()
    expect(browser.database.stores.get('accountPins')?.rows).toHaveLength(0)
  })

  it('is refused at the sign-in when the password does not open it', async () => {
    const { userId } = await signUp()
    const forger = await prepareRegistration('the password of eve')
    await server.open(server.newBrowser())
    intercept(async (path, honest) => {
      if (path !== '/auth/login') return honest()
      const session = await readSession(honest)
      if (session.vault) session.vault.password_envelope = forger.body.vault_password_envelope
      return Response.json(session)
    })
    await expect(signInWithPassword('ada', PASSWORD)).rejects.toThrow(WrongAccountError)
    intercept(async (path, honest) =>
      path === '/auth/login' ? Response.json({ ...(await readSession(honest)), vault: null }) : honest(),
    )
    await expect(signInWithPassword('ada', PASSWORD)).rejects.toThrow(WrongAccountError)
    expect(server.users.has(userId)).toBe(true)
    expect(peekVault()).toBeNull()
  })

  it('makes the browser ask for the password when only its device envelope is unusable', async () => {
    const { controller } = await signUp()
    for (const device of server.devices.values()) device.envelope = 'AAAA'
    const reloaded = await server.open()
    expect(reloaded.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    await reloaded.unlockWithPassword(PASSWORD)
    expect(reloaded.getState().status).toBe('authenticated')
    await controller.refresh()
    expect(server.devices.size).toBe(1)
  })
})

it.each([2, 3])('refuses a vault key sealed with a stolen account key after a rotation (version %i)', async (version) => {
  const { userId } = await signUp()
  const { accountKeyPair, vaultKey: stolen } = getVault()
  await sendRotation(await prepareRotation(PASSWORD))
  const honest = getVault().vaultKey
  const evil = generateVaultKey()
  const current = fromBase64Url(server.users.get(userId)?.register.account_private_envelope ?? '')
  // The account key pair never changes, so a thief can seal the stolen one under any vault key.
  const accountEnvelope = toBase64Url(await resealAccountKey(honest, evil, current, userId, accountKeyPair.publicKey))
  intercept(async (path, answer) => {
    if (path !== '/session' && path !== '/vault/unlock') return answer()
    const session = await readSession(answer)
    const { device, vault } = session
    if (!device || !vault) throw new Error('Missing device')
    const scope = { userId, deviceId: device.id, vaultVersion: version }
    const envelope = await sealVaultKeyForDevice(accountKeyPair, fromBase64Url(device.public_key), evil, scope)
    session.vault = { ...vault, version, device_envelope: toBase64Url(envelope), account_private_envelope: accountEnvelope }
    return Response.json(session)
  })
  const browser = await server.open()
  expect(browser.getState()).toMatchObject({ status: 'locked', reason: 'password' })
  await browser.unlockWithPassword(PASSWORD)
  expect(browser.getState()).toMatchObject({ status: 'locked', reason: 'damaged' })
  expect(peekVault()).toBeNull()

  server.install()
  expect((await server.open()).getState().status).toBe('authenticated')
  expect(equalBytes(getVault().vaultKey, honest)).toBe(true)
  expect(equalBytes(honest, stolen)).toBe(false)
})

it('refuses the vault from before a rotation, until the new one is back', async () => {
  const { controller } = await signUp()
  const old = await currentSession()
  await sendRotation(await prepareRotation(PASSWORD))
  intercept((path, honest) => (path === '/session' ? Promise.resolve(Response.json(old)) : honest()))
  for (const browser of [controller, await server.open()]) {
    await browser.refresh()
    expect(browser.getState()).toMatchObject({ status: 'locked', reason: 'rolled-back' })
    expect(peekVault()).toBeNull()
  }
  server.install()
  await controller.refresh()
  expect(controller.getState().status).toBe('authenticated')
  expect(getVault().vaultVersion).toBe(2)
})

describe('a session of another account', () => {
  async function bobAndAda() {
    const bob = await signUp('bob', 'the password of bob')
    const bobSession = await currentSession()
    await bob.controller.signOut()
    const ada = await signUp('ada')
    return { bob, bobSession, ada }
  }

  it('is refused at sign-in with a password', async () => {
    const { bobSession, ada } = await bobAndAda()
    await ada.controller.signOut()
    bobSession.user.username = 'ada'
    intercept((path, honest) => (path === '/auth/login' ? Promise.resolve(Response.json(bobSession)) : honest()))
    await expect(signInWithPassword('ada', PASSWORD)).rejects.toThrow(WrongAccountError)
    expect(peekVault()).toBeNull()
  })

  it('is refused after registration and recovery', async () => {
    const { bobSession, ada } = await bobAndAda()
    const started = await startRecovery('ada', ada.recoveryKey)
    const recovery = await prepareRecovery(started, 'another long password')
    const registration = await prepareRegistration(PASSWORD)
    const swapped = ['/auth/register', '/auth/recovery/finish', '/auth/login']
    intercept((path, honest) => (swapped.includes(path) ? Promise.resolve(Response.json(bobSession)) : honest()))
    await expect(register(registration, { username: 'eve' })).rejects.toThrow(WrongAccountError)
    await expect(finishRecovery(started, recovery)).rejects.toThrow(WrongAccountError)
    await expect(resolveRecovery(started, recovery)).rejects.toThrow(WrongAccountError)
  })

  it('ends the open one and stays out until the user signs in again', async () => {
    const { bob, bobSession, ada } = await bobAndAda()
    intercept((path, honest) => (path === '/session' ? Promise.resolve(Response.json(bobSession)) : honest()))
    for (let poll = 0; poll < 3; poll++) {
      await ada.controller.refresh()
      expect(ada.controller.getState()).toMatchObject({ status: 'unauthenticated', ended: true })
      expect(peekVault()).toBeNull()
    }
    server.install()
    const { session, password } = await signInWithPassword('bob', 'the password of bob')
    await ada.controller.openSession(session, password)
    expect(peekVault()?.userId).toBe(bob.userId)
  })

  it('is not opened by the poll that follows a sign-in without a password', async () => {
    const { bobSession, ada } = await bobAndAda()
    await ada.controller.signOut()
    const named = { ...bobSession, user: { ...bobSession.user, username: 'ada' } }
    intercept((path, honest) => (path === '/session' ? Promise.resolve(Response.json(named)) : honest()))
    await ada.controller.openSession({ ...named, vault: null, device: null })
    for (let poll = 0; poll < 2; poll++) {
      expect(ada.controller.getState()).toMatchObject({ status: 'locked', reason: 'other-account' })
      expect(peekVault()).toBeNull()
      await ada.controller.refresh()
    }
  })

  it('is refused by name, also without a password as with a passkey', async () => {
    const { bobSession, ada } = await bobAndAda()
    await ada.controller.signOut()
    intercept((path, honest) => (path === '/auth/login' ? Promise.resolve(Response.json(bobSession)) : honest()))
    await expect(signInWithPassword('ada', PASSWORD)).rejects.toThrow(WrongAccountError)
    const stranger = { ...bobSession, user: { ...bobSession.user, id: 'f'.repeat(32), username: 'ada' } }
    await ada.controller.openSession(stranger)
    expect(ada.controller.getState()).toMatchObject({ status: 'locked', reason: 'other-account' })
    expect(peekVault()).toBeNull()
  })

  it('is refused when the password unlocks a locked browser', async () => {
    const { bobSession, ada } = await bobAndAda()
    server.currentBrowser().database.stores.forEach((store) => (store.rows = []))
    const controller = await server.open()
    expect(controller.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    intercept((path, honest) => (path === '/vault/unlock' ? Promise.resolve(Response.json(bobSession)) : honest()))
    await expect(controller.unlockWithPassword(PASSWORD)).rejects.toThrow(WrongAccountError)
    expect(controller.getState()).toMatchObject({ status: 'unauthenticated', ended: true })
    expect(peekVault()).toBeNull()
    await ada.controller.signOut()
  })

  it('is refused when a passkey belongs to another user ID', async () => {
    const { bob, bobSession, ada } = await bobAndAda()
    await ada.controller.signOut()
    let userId: string | null = null
    vi.stubGlobal('navigator', Object.create(navigator, {
      credentials: {
        value: {
          get: () => {
            const empty = new ArrayBuffer(0)
            const userHandle = userId === null ? null : fromHex(userId).buffer
            const response = { authenticatorData: empty, clientDataJSON: empty, signature: empty, userHandle }
            return Promise.resolve({ id: 'x', rawId: empty, type: 'public-key', response })
          },
        },
      },
    }) as Navigator)
    onTestFinished(() => void vi.unstubAllGlobals())
    intercept((path, honest) => {
      if (path === '/auth/passkey/begin') {
        return Promise.resolve(Response.json({ challenge_id: 'x', options: { challenge: 'AAAA' } }))
      }
      return path === '/auth/passkey/finish' ? Promise.resolve(Response.json(bobSession)) : honest()
    })
    await expect(signInWithPasskey()).resolves.toEqual(bobSession)
    userId = bob.userId
    await expect(signInWithPasskey()).resolves.toEqual(bobSession)
    userId = ada.userId
    await expect(signInWithPasskey()).rejects.toThrow(WrongAccountError)
  })

  it('gets a name only after its password was checked', async () => {
    const prepared = await prepareRegistration(PASSWORD)
    server.loseAnswerTo = '/auth/register'
    await expect(register(prepared, { username: 'ada' })).rejects.toThrow()
    const adaSession = await currentSession()
    const eve = await server.open()
    expect(eve.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    const named = { ...adaSession, user: { ...adaSession.user, username: 'eve' } }
    const swapped = ['/auth/login', '/vault/unlock', '/session']
    intercept((path, honest) => (swapped.includes(path) ? Promise.resolve(Response.json(named)) : honest()))
    await expect(signInWithPassword('eve', 'the password of eve')).rejects.toThrow(WrongAccountError)
    await eve.refresh()
    expect(eve.getState()).toMatchObject({ status: 'locked', reason: 'password' })
    await eve.unlockWithPassword('the password of eve')
    expect(eve.getState()).toMatchObject({ status: 'locked', reason: 'damaged' })
    expect(peekVault()).toBeNull()

    server.install()
    const ada = await server.open()
    await ada.unlockWithPassword(PASSWORD)
    expect(ada.getState().status).toBe('authenticated')
    expect((await server.open()).getState().status).toBe('authenticated')
  })

  it('is suspected when a known server claims to be new', async () => {
    const { controller } = await signUp()
    await controller.signOut()
    server.status = { ...server.status, initialized: false }
    show('/login')
    expect(await screen.findByText(/this browser already knows an account/, {}, WAIT)).toBeVisible()
  }, 20_000)

  it('lets a new registration take over a name after the server was set up again', async () => {
    await signUp()
    server.users.clear()
    server.sessions.clear()
    const { controller } = await signUp()
    expect(controller.getState().status).toBe('authenticated')
    expect((await server.open()).getState().status).toBe('authenticated')
  })

  it('closes open dialogs with their typed passwords', async () => {
    const { bobSession } = await bobAndAda()
    show('/settings/security')
    await userEvent.click(await screen.findByRole('button', { name: 'Change password' }, WAIT))
    await userEvent.type(await screen.findByLabelText(/Current password/), PASSWORD)
    intercept((path, honest) => {
      if (path === '/session') return Promise.resolve(Response.json(bobSession))
      return path === '/x' ? Promise.resolve(failure(403, 'csrf')) : honest()
    })
    await api.get('/x').catch(() => undefined)
    expect(await screen.findByRole('heading', { name: 'Sign in' }, WAIT)).toBeVisible()
    expect(screen.queryByLabelText(/Current password/)).not.toBeInTheDocument()
    expect(peekVault()).toBeNull()
  }, 40_000)
})

describe('a failed check after a lost answer', () => {
  async function confirmRecoveryKey(): Promise<string> {
    const key = (await screen.findByText(/^([A-Z2-7]{4}-){7}[A-Z2-7]{4}$/, {}, WAIT)).textContent
    await userEvent.click(screen.getByRole('button', { name: 'I saved it' }))
    for (const field of screen.getAllByRole('textbox', { name: /^Group/ })) {
      const label = /Group (\d)/.exec((field as HTMLInputElement).labels?.[0]?.textContent ?? '')?.[1]
      await userEvent.type(field, key.split('-')[Number(label) - 1] ?? '')
    }
    return key
  }

  const checkAgain = async () => userEvent.click(await screen.findByRole('button', { name: 'Check again' }, WAIT))

  it.each([
    ['Replace recovery key', '/account/recovery', '/account/recovery', 429, 'rate_limited'],
    ['Replace recovery key', '/account/recovery', '/account/recovery', 409, 'conflict'],
    ['Replace vault key', '/vault/rotate', '/session', 429, 'rate_limited'],
  ])('%s keeps both keys (%s, %s %i)', async (button, lost, failing, status, code) => {
    const { recoveryKey } = await signUp()
    show('/settings/security')
    await userEvent.click(await screen.findByRole('button', { name: button }, WAIT))
    await userEvent.type(await screen.findByLabelText(/Current password/), PASSWORD)
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    const key = await confirmRecoveryKey()
    server.loseAnswerTo = lost
    await userEvent.click(screen.getByRole('button', { name: 'Finish' }))
    await screen.findByRole('button', { name: 'Check again' }, WAIT)
    intercept((path, honest) => (path === failing ? Promise.resolve(failure(status, code)) : honest()))
    await checkAgain()
    expect(await screen.findByText(/Too many attempts|Wait a moment and check again/)).toBeVisible()
    expect(screen.getByText(/Keep both recovery keys/)).toBeVisible()
    expect(screen.queryByText(/Throw it away|was not applied/)).not.toBeInTheDocument()
    server.install()
    await checkAgain()
    expect(await screen.findByText(/new recovery key is active|so is the new recovery key/, {}, WAIT)).toBeVisible()
    await expect(startRecovery('ada', recoveryKey)).rejects.toMatchObject({ code: 'unauthorized' })
    await expect(startRecovery('ada', key)).resolves.toBeDefined()
  }, 50_000)

  it.each(['lost', 'unusable'])('stays open in the account recovery after a %s answer', async (kind) => {
    const { recoveryKey } = await signUp()
    await server.open(server.newBrowser())
    show('/recovery')
    await userEvent.type(await screen.findByLabelText(/Username/, {}, WAIT), 'ada')
    await userEvent.type(screen.getByLabelText(/Recovery key/), recoveryKey)
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await userEvent.type(await screen.findByLabelText(/New password/, {}, WAIT), 'another long password')
    await userEvent.type(screen.getByLabelText(/Repeat password/), 'another long password')
    await userEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await confirmRecoveryKey()
    if (kind === 'lost') server.loseAnswerTo = '/auth/recovery/finish'
    else {
      intercept(async (path, honest) => {
        const answer = await honest()
        return path === '/auth/recovery/finish' ? Response.json({}) : answer
      })
    }
    await userEvent.click(screen.getByRole('button', { name: 'Recover account' }))
    await screen.findByRole('button', { name: 'Check again' }, WAIT)
    intercept((path, honest) =>
      path === '/auth/login' ? Promise.resolve(failure(429, 'rate_limited')) : honest(),
    )
    await checkAgain()
    expect(await screen.findByText(/Too many attempts/)).toBeVisible()
    expect(screen.getByText(/Keep both recovery keys and both passwords/)).toBeVisible()
    expect(screen.queryByText(/not valid/)).not.toBeInTheDocument()
    server.install()
    await checkAgain()
    expect(await screen.findByRole('heading', { level: 1, name: 'My Files' }, WAIT)).toBeVisible()
  }, 50_000)

  it('tries the new password before it calls a recovery rejected', async () => {
    const { recoveryKey, userId } = await signUp()
    const started = await startRecovery('ada', recoveryKey)
    const prepared = await prepareRecovery(started, 'another long password')
    // The connection repeats the request after the server has applied it.
    intercept(async (path, honest) => {
      if (path === '/auth/recovery/finish') await honest()
      return honest()
    })
    expect((await finishRecovery(started, prepared)).user.id).toBe(userId)
    intercept((path, honest) =>
      path === '/auth/login' ? Promise.resolve(failure(429, 'rate_limited')) : honest(),
    )
    const cause = await finishRecovery(started, prepared).catch((error: unknown) => error)
    expect(isNotApplied(cause)).toBe(false)
    expect(cause).toMatchObject({ message: expect.stringMatching(/Too many attempts/) as string })
  })

  it('recognizes proof that a recovery can no longer be applied', async () => {
    const { recoveryKey, userId } = await signUp()
    const started = await startRecovery('ada', recoveryKey)
    const prepared = await prepareRecovery(started, 'another long password')
    const account = server.users.get(userId)
    if (account) account.version = 2
    await expect(resolveRecovery({ ...started, token: 'expired' }, prepared)).rejects.toThrow(ChangeNotAppliedError)
  })
})

describe('sign-out', () => {
  it('locks other tabs even when the server cannot be reached', async () => {
    const { controller } = await signUp()
    const other = await server.open()
    const stops = [controller.start(), other.start()]
    onTestFinished(() => stops.forEach((stop) => stop()))
    await Promise.all([controller.refresh(), other.refresh()])
    intercept(() => Promise.reject(new TypeError('offline')))
    await controller.signOut()
    await waitFor(() => expect(other.getState()).toMatchObject({ status: 'unauthenticated', signOut: 'failed' }))
    server.install()
    await controller.signOut()
    await waitFor(() => expect(other.getState()).not.toHaveProperty('signOut'))
    expect(server.sessions.size).toBe(0)
  })

  it('locks at once, although a request hangs', async () => {
    const { controller } = await signUp()
    const asked = newGate()
    intercept((path, honest, { signal }) => {
      if (path !== '/session') return honest()
      asked.open()
      return new Promise((_, reject) => signal?.addEventListener('abort', () => reject(new TypeError('aborted'))))
    })
    const refresh = controller.refresh().catch(() => undefined)
    await asked.promise
    const signOut = controller.signOut()
    expect(peekVault()).toBeNull()
    expect(controller.getState()).toMatchObject({ status: 'unauthenticated', signOut: 'pending' })
    await Promise.all([refresh, signOut])
    expect(server.sessions.size).toBe(0)
    expect(controller.getState()).toMatchObject({ status: 'unauthenticated', ended: false })
    expect(controller.getState()).not.toHaveProperty('signOut')
  })

  it('says so when the server could not be told, and does not unlock again', async () => {
    const { controller } = await signUp()
    intercept(() => Promise.reject(new TypeError('offline')))
    await controller.signOut()
    expect(peekVault()).toBeNull()
    expect(controller.getState()).toMatchObject({ signOut: 'failed' })
    server.install()
    await controller.refresh()
    expect(peekVault()).toBeNull()
    await controller.signOut()
    expect(server.sessions.size).toBe(0)
    expect(controller.getState()).toMatchObject({ status: 'unauthenticated', server: { initialized: true } })
  })

  it('is not undone by a rotation that finishes later', async () => {
    const { controller } = await signUp()
    const prepared = await prepareRotation(PASSWORD)
    const sent = newGate()
    const gate = newGate()
    intercept(async (path, honest) => {
      const answer = await honest()
      if (path === '/vault/rotate') {
        sent.open()
        await gate.promise
      }
      return answer
    })
    const rotation = sendRotation(prepared)
    await sent.promise
    await controller.signOut()
    gate.open()
    await rotation
    expect(peekVault()).toBeNull()
  })
})

it('never reseals an account key other than the trusted one', async () => {
  const { userId } = await signUp()
  const other = await createAccountKey(getVault().vaultKey, userId)
  intercept(async (path, honest) => {
    if (path !== '/session') return honest()
    const session = await readSession(honest)
    if (session.vault) session.vault.account_private_envelope = toBase64Url(other.envelope)
    return Response.json(session)
  })
  await expect(prepareRotation(PASSWORD)).rejects.toThrow(PinnedKeyMismatchError)
  expect(server.sent('/vault/rotate')).toBeUndefined()
})

describe('texts from the server', () => {
  it.each(['forbidden', 'constructor'])('are not shown as our own message (%s)', async (code) => {
    server.status = { ...server.status, initialized: true }
    show('/login')
    await userEvent.type(await screen.findByLabelText(/Username/, {}, WAIT), 'ada')
    await userEvent.type(screen.getByLabelText(/^Password/), PASSWORD)
    intercept(() => Promise.resolve(failure(403, code, 'Call this number')))
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(/This is not allowed|Unexpected answer/)
    expect(screen.queryByText(/Call this/)).not.toBeInTheDocument()
  }, 20_000)
})

it('a public link neither asks for the session nor sends cookies', async () => {
  await signUp()
  setVault(null)
  const asked: string[] = []
  intercept((path, honest, { credentials }) => {
    asked.push(`${path.replace(/[0-9a-f]{32}/, '{id}')} ${credentials ?? ''}`)
    return path.startsWith('/public') ? Promise.resolve(failure(410, 'gone')) : honest()
  })
  const id = 'a'.repeat(32)
  await api.get(`/public/shares/${id}`).catch(() => undefined)
  const router = createMemoryRouter(routes, { initialEntries: [`/s/${id}`] })
  renderUi(<RouterProvider router={router} />)
  expect(await screen.findByText('This link is incomplete', {}, WAIT)).toBeVisible()
  expect(asked).toEqual(['/public/shares/{id} omit'])
  expect(peekVault()).toBeNull()
  await act(() => router.navigate('/files'))
  expect(await screen.findByRole('heading', { level: 1, name: 'My Files' }, WAIT)).toBeVisible()
  await act(() => router.navigate(`/s/${id}`))
  await waitFor(() => expect(peekVault()).toBeNull())
}, 40_000)

it.each(['session', 'unlock'])('a late %s opens nothing behind a public page', async (late) => {
  await signUp()
  setVault(null)
  const asked = newGate()
  const gate = newGate()
  intercept(async (path, honest) => {
    if (path.startsWith('/public')) return failure(410, 'gone')
    if (path !== '/session') return honest()
    if (late === 'unlock') {
      const answer = await honest()
      asked.open()
      return answer
    }
    asked.open()
    await gate.promise
    return honest()
  })
  const router = createMemoryRouter(routes, { initialEntries: ['/files'] })
  renderUi(<RouterProvider router={router} />)
  const opened = vi.fn()
  onTestFinished(
    onVaultChange(() => {
      if (peekVault()) opened()
    }),
  )
  await asked.promise
  await act(() => router.navigate(`/s/${'a'.repeat(32)}`))
  expect(await screen.findByText('This link is incomplete', {}, WAIT)).toBeVisible()
  opened.mockClear()
  gate.open()
  await act(() => new Promise((resolve) => setTimeout(resolve, 500)))
  expect(opened).not.toHaveBeenCalled()
  expect(peekVault()).toBeNull()
}, 40_000)

describe('invite link', () => {
  it.each([
    ['good%2Dcode', 'good-code'],
    ['100%', '100%'],
  ])('is removed from the address (%s)', async (fragment, shown) => {
    server.status = { initialized: true, registration_open: false, version: 'test' }
    window.history.replaceState(null, '', `/register#${fragment}`)
    show('/register')
    expect(await screen.findByLabelText(/^Invite code/, {}, WAIT)).toHaveValue(shown)
    expect(window.location.href).toMatch(/\/register$/)
    window.history.replaceState(null, '', '/')
  }, 20_000)
})
