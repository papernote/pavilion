import { vi } from 'vitest'
import type * as Credentials from '@/services/auth/credentials'
import { WrongPasswordError } from '@/services/auth/errors'

export const ACCOUNT_PASSWORD = 'password of the account'
export const SAFE_PASSWORD = 'password of the vault'

/** For vi.mock, because the fake file server knows no accounts. */
export async function mockCredentials(load: () => Promise<typeof Credentials>): Promise<typeof Credentials> {
  return {
    ...(await load()),
    confirmPassword: vi.fn((password: string) =>
      password === ACCOUNT_PASSWORD ? Promise.resolve('auth-key') : Promise.reject(new WrongPasswordError()),
    ),
  }
}
