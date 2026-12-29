import { useSyncExternalStore } from 'react'
import type { AccountKeyPair, Bytes, VaultKey } from '@/services/crypto'

export interface Vault {
  userId: string
  vaultKey: VaultKey
  vaultVersion: number
  accountKeyPair: AccountKeyPair
  accountPublicKey: Bytes
}

export class VaultLockedError extends Error {
  override name = 'VaultLockedError'

  constructor() {
    super('The vault is locked')
  }
}

let current: Vault | null = null
const listeners = new Set<() => void>()

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function setVault(vault: Vault | null): void {
  if (vault === current) return
  current = vault
  listeners.forEach((listener) => listener())
}

/** Runs the listener after every unlock, rotation and lock, for work that outlives a component. */
export const onVaultChange = subscribe

export const peekVault = (): Vault | null => current

/** Throws VaultLockedError after sign-out, so call it again after long waits. */
export function getVault(): Vault {
  if (!current) throw new VaultLockedError()
  return current
}

/** Only for components below RequireSession, which renders them while the vault is open. */
export function useVault(): Vault {
  const vault = useSyncExternalStore(subscribe, peekVault)
  if (!vault) throw new VaultLockedError()
  return vault
}
