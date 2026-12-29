import { api } from '@/services/api/client'
import type { AddDeviceRequest, Device } from '@/services/api/types'
import { generateDeviceKeyPair, newId, type StoredDevice } from '@/services/crypto'
import { getVault, type Vault } from '@/services/vault/session'
import { withKeyStore } from './keyStore'
import { requestPersistentStorage } from './persistence'
import { newDeviceFor } from './registration'

/** Lets this browser open the vault without the password from now on. */
export async function registerThisDevice(vault: Vault, authKey: string): Promise<void> {
  const { userId, vaultKey, vaultVersion, accountKeyPair } = vault
  const device: StoredDevice = { deviceId: newId(), keyPair: await generateDeviceKeyPair() }
  await withKeyStore((store) => store.saveCandidateDevice(userId, device))
  await api.post('/devices', {
    current_auth_key: authKey,
    vault_version: vaultVersion,
    device: await newDeviceFor(device, accountKeyPair, vaultKey, { userId, vaultVersion }),
  } satisfies AddDeviceRequest)
  await withKeyStore((store) => store.activateDevice(userId, device.deviceId))
  requestPersistentStorage()
}

export async function removeDevice(device: Device): Promise<void> {
  const { userId } = getVault()
  await api.delete(`/devices/${device.id}`)
  if (device.current) await withKeyStore((store) => store.forgetUser(userId))
}
