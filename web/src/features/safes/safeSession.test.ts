import { beforeEach, describe, expect, it, vi } from 'vitest'
import { UserError } from '@/features/files/errors'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import { WrongPasswordError } from '@/services/auth/errors'
import { withKeyStore } from '@/services/auth/keyStore'
import { fromBase64Url, generateVaultKey, newId, openSafeHeader, resealSafeHeader, toBase64Url } from '@/services/crypto'
import { getVault, setVault } from '@/services/vault/session'
import { openTestVault } from '@/test/utils'
import { retryDefaults } from '@/utils/retry'
import { autoLock, startAutoLock } from './autoLock'
import { createFolder, type SafeBuild } from './safeIndex'
import { SafeClosedError, safeSessions } from './safeSession'
import { ACCOUNT_PASSWORD, SAFE_PASSWORD } from './testing/openSafe'

vi.mock('@/services/auth/credentials', async (load) => (await import('./testing/openSafe')).mockCredentials(load))

let server: FakeFileServer
let id: string

beforeEach(async () => {
  retryDefaults.baseDelay = 1
  openTestVault()
  server = new FakeFileServer().install()
  await withKeyStore((store) => store.pinAccountKey(getVault().userId, getVault().accountPublicKey))
  id = await safeSessions.create('Private', SAFE_PASSWORD)
})

const folder = (name: string) => createFolder(newId(), null, name)
const names = () => Array.from(safeSessions.get(id)?.tree.values() ?? [], ({ name }) => name).sort()
const stored = () => {
  const safe = server.safes.get(id)
  if (!safe) throw new Error('Unknown safe')
  return safe
}
const reopen = async () => {
  safeSessions.lock(id)
  await safeSessions.unlock(id, SAFE_PASSWORD)
}

/** Saves the change as another device would, without this session noticing. */
async function changeElsewhere(build: SafeBuild) {
  const { header, revision, index_envelope } = stored()
  const before = { header, revision, index_envelope }
  await safeSessions.change(id, build)
  const after = { revision: stored().revision, index_envelope: stored().index_envelope }
  Object.assign(stored(), before)
  await reopen()
  Object.assign(stored(), after)
}

describe('passwords', () => {
  it('opens only with the password of the vault', async () => {
    safeSessions.lock(id)
    expect(safeSessions.get(id)).toBeNull()
    expect(safeSessions.getList().safes).toEqual([{ id, name: 'Private' }])
    await expect(safeSessions.unlock(id, ACCOUNT_PASSWORD)).rejects.toThrow(WrongPasswordError)
    expect(safeSessions.get(id)).toBeNull()
    await safeSessions.unlock(id, SAFE_PASSWORD)
    expect(safeSessions.get(id)?.name).toBe('Private')
  })

  it('refuses the password of the account', async () => {
    await expect(safeSessions.create('Other', ACCOUNT_PASSWORD)).rejects.toThrow(UserError)
    await expect(safeSessions.changePassword(id, SAFE_PASSWORD, ACCOUNT_PASSWORD)).rejects.toThrow(UserError)
    expect(server.safes.size).toBe(1)
  })

  it('can be changed without touching the contents', async () => {
    await safeSessions.change(id, folder('Kept'))
    const { index_envelope } = stored()
    await expect(safeSessions.changePassword(id, 'something else', 'the next password')).rejects.toThrow(WrongPasswordError)
    await safeSessions.changePassword(id, SAFE_PASSWORD, 'the next password')
    expect(stored().index_envelope).toBe(index_envelope)
    safeSessions.lock(id)
    await expect(safeSessions.unlock(id, SAFE_PASSWORD)).rejects.toThrow(WrongPasswordError)
    await safeSessions.unlock(id, 'the next password')
    expect(names()).toEqual(['Kept'])
  })

  it('stay usable when the account key is replaced during a change', async () => {
    const { vaultKey, userId } = getVault()
    const next = generateVaultKey()
    const scope = { userId, safeId: id }
    const resealed = toBase64Url(await resealSafeHeader(vaultKey, next, fromBase64Url(stored().header), scope))
    server.before = ({ method, path }) => {
      if (method !== 'GET' || path !== '/safes') return
      server.before = null
      stored().header = resealed
      setVault({ ...getVault(), vaultKey: next, vaultVersion: 2 })
    }
    await safeSessions.rename(id, 'Renamed')
    expect((await openSafeHeader(next, fromBase64Url(stored().header), scope)).name).toBe('Renamed')
    await reopen()
    expect(safeSessions.get(id)?.name).toBe('Renamed')
  })

  it('never reach the server, and neither do names', async () => {
    await safeSessions.change(id, folder('Tax fraud'))
    await safeSessions.rename(id, 'Renamed')
    const sent = JSON.stringify(server.requests)
    for (const secret of [SAFE_PASSWORD, ACCOUNT_PASSWORD, 'Tax fraud', 'Renamed', 'Private']) expect(sent).not.toContain(secret)
    expect(safeSessions.getList().safes).toEqual([{ id, name: 'Renamed' }])
  })
})

describe('saving', () => {
  it('puts changes made at the same time into few saves', async () => {
    await Promise.all(['a', 'b', 'c', 'd'].map((name) => safeSessions.change(id, folder(name))))
    expect(names()).toEqual(['a', 'b', 'c', 'd'])
    expect(server.count('PUT', /\/index$/)).toBe(2)
    await reopen()
    expect(names()).toEqual(['a', 'b', 'c', 'd'])
  })

  it('repeats a change on top of what another device saved', async () => {
    await changeElsewhere(folder('theirs'))
    expect(names()).toEqual([])
    await safeSessions.change(id, folder('ours'))
    expect(names()).toEqual(['ours', 'theirs'])
  })

  it('reports a change that no longer fits, but keeps the others', async () => {
    await changeElsewhere(folder('Same'))
    const results = await Promise.allSettled([safeSessions.change(id, folder('same')), safeSessions.change(id, folder('other'))])
    expect(results.map(({ status }) => status)).toEqual(['rejected', 'fulfilled'])
    expect(names()).toEqual(['Same', 'other'])
  })

  it('survives a lost answer', async () => {
    server.fail('PUT', /\/index$/, 'lost-answer')
    await safeSessions.change(id, folder('once'))
    expect(names()).toEqual(['once'])
    expect(stored().revision).toBe(2)
  })

  it('refuses to continue from an older version', async () => {
    const { revision, index_envelope } = stored()
    await safeSessions.change(id, folder('new'))
    Object.assign(stored(), { revision, index_envelope })
    await expect(safeSessions.change(id, folder('newer'))).rejects.toThrow(UserError)
    expect(stored().revision).toBe(revision)
    for (let opened = 0; opened < 2; opened++) {
      await reopen()
      expect(safeSessions.get(id)?.isRolledBack).toBe(true)
    }
  })
})

describe('locking', () => {
  it('drops the key and refuses changes', () => {
    safeSessions.lock(id)
    expect(() => safeSessions.change(id, folder('late'))).toThrow(SafeClosedError)
    expect(safeSessions.isClosing(id)).toBe(false)
  })

  it('hides the vault at once but keeps the key for running transfers', async () => {
    const release = safeSessions.hold(id)
    safeSessions.lock(id)
    expect(safeSessions.get(id)).toBeNull()
    expect(safeSessions.isClosing(id)).toBe(true)
    await safeSessions.change(id, folder('finished'))
    release()
    await expect.poll(() => safeSessions.isClosing(id)).toBe(false)
    await safeSessions.unlock(id, SAFE_PASSWORD)
    expect(names()).toEqual(['finished'])
  })

  it('happens at once when the user signs out', () => {
    safeSessions.hold(id)
    setVault(null)
    expect(safeSessions.get(id)).toBeNull()
    expect(safeSessions.isClosing(id)).toBe(false)
    expect(safeSessions.getList().safes).toEqual([])
  })

  it('happens without activity, also when the computer slept', () => {
    vi.useFakeTimers()
    const stop = startAutoLock()
    try {
      vi.advanceTimersByTime(autoLock.idleTime - 1000)
      window.dispatchEvent(new Event('keydown'))
      vi.advanceTimersByTime(autoLock.idleTime - 1000)
      expect(safeSessions.get(id)).not.toBeNull()
      // Timers stand still during sleep, so the first event afterwards has to notice the time.
      vi.setSystemTime(Date.now() + autoLock.idleTime)
      window.dispatchEvent(new Event('pointermove'))
      expect(safeSessions.get(id)).toBeNull()
    } finally {
      stop()
      vi.useRealTimers()
    }
  })
})

it('ignores a list that was overtaken by a newer one', async () => {
  const send = globalThis.fetch
  let deliver: () => void = () => undefined
  const gate = new Promise<void>((resolve) => (deliver = resolve))
  vi.stubGlobal('fetch', async (...request: Parameters<typeof fetch>) => {
    const response = await send(...request)
    await gate
    return response
  })
  const late = safeSessions.reload()
  await expect.poll(() => server.requests.at(-1)?.path).toBe('/safes')
  vi.stubGlobal('fetch', send)
  await safeSessions.delete(id, ACCOUNT_PASSWORD)
  deliver()
  await late
  expect(safeSessions.getList().safes).toEqual([])
})

it('deletes a vault only with the password of the account', async () => {
  await expect(safeSessions.delete(id, SAFE_PASSWORD)).rejects.toThrow(WrongPasswordError)
  expect(server.safes.size).toBe(1)
  await safeSessions.delete(id, ACCOUNT_PASSWORD)
  expect(server.safes.size).toBe(0)
  expect(safeSessions.getList().safes).toEqual([])
})
