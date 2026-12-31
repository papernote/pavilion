import type { ReadableItem } from '@/features/files/item'
import { t } from '@/i18n'
import { api } from '@/services/api/client'
import type { CreateShareRequest, Share, SharesResponse, Timestamp, UserLookup } from '@/services/api/types'
import { AccountError } from '@/services/auth/errors'
import {
  accountFingerprint,
  createLinkPasswordKeys,
  formatShareLink,
  fromBase64Url,
  generateLinkSecret,
  generateShareKey,
  newId,
  sealSharedNodeKey,
  sealShareKeyForLink,
  sealShareKeyForLinkPassword,
  sealShareKeyForOwner,
  sealShareKeyForUser,
  toBase64Url,
  type Bytes,
  type ShareKey,
} from '@/services/crypto'
import { getVault } from '@/services/vault/session'
import { withRetry } from '@/utils/retry'

export interface Recipient {
  id: string
  username: string
  /** The key that the fingerprint was made of, and the only one used for sealing. */
  publicKey: Bytes
  fingerprint: string
}

export const loadShares = (signal?: AbortSignal) => api.get<SharesResponse>('/shares', signal ? { signal } : {})

export async function findRecipient(input: string): Promise<Recipient> {
  const username = input.trim().toLowerCase()
  if (!/^[a-z0-9._-]{3,32}$/.test(username)) throw new AccountError(t('sharing.usernameInvalid'))
  const user = await api.get<UserLookup>('/users/lookup', { query: { username } })
  if (user.username !== username) throw new AccountError(t('sharing.userMismatch'))
  if (user.id === getVault().userId) throw new AccountError(t('sharing.ownAccount'))
  const publicKey = fromBase64Url(user.public_key)
  return { id: user.id, username, publicKey, fingerprint: await accountFingerprint(user.id, publicKey) }
}

// The server accepts an identical request again, so a lost answer cannot create a second share.
const send = (request: CreateShareRequest) => withRetry(() => api.post<Share>('/shares', request), { attempts: 3 })

const expiryField = (expiresAt: Timestamp | null) => (expiresAt === null ? {} : { expires_at: expiresAt })

const sealItems = (key: ShareKey, shareId: string, items: readonly ReadableItem[]) =>
  Promise.all(
    items.map(async (item) => ({
      node_id: item.id,
      key_envelope: toBase64Url(await sealSharedNodeKey(key, item.key, shareId, item.id)),
    })),
  )

/** Lets the owner's browsers add new files later. */
async function ownerFields(key: ShareKey, shareId: string, updates: boolean): Promise<Pick<CreateShareRequest, 'owner_envelope' | 'vault_version'>> {
  if (!updates) return {}
  const { userId, vaultKey, vaultVersion } = getVault()
  return { owner_envelope: toBase64Url(await sealShareKeyForOwner(vaultKey, key, userId, shareId)), vault_version: vaultVersion }
}

export async function shareWithUser(
  items: readonly ReadableItem[],
  recipient: Recipient,
  expiresAt: Timestamp | null = null,
  updates = false,
): Promise<Share> {
  const { userId, accountKeyPair } = getVault()
  const id = newId()
  const key = generateShareKey()
  const envelope = await sealShareKeyForUser(accountKeyPair, recipient.publicKey, key, {
    shareId: id,
    ownerId: userId,
    recipientId: recipient.id,
  })
  return send({
    id,
    type: 'user',
    recipient_id: recipient.id,
    envelope: toBase64Url(envelope),
    items: await sealItems(key, id, items),
    ...expiryField(expiresAt),
    ...(await ownerFields(key, id, updates)),
  })
}

interface LinkOptions {
  password?: string | null
  updates?: boolean
}

/** Returns the only copy of the complete link. */
export async function createLink(
  items: readonly ReadableItem[],
  expiresAt: Timestamp | null,
  { password = null, updates = false }: LinkOptions = {},
): Promise<string> {
  const id = newId()
  const secret = generateLinkSecret()
  const key = generateShareKey()
  const locked = password === null ? null : await createLinkPasswordKeys(secret, password)
  const envelope = locked ? await sealShareKeyForLinkPassword(locked.wrapKey, key, id) : await sealShareKeyForLink(secret, key, id)
  await send({
    id,
    type: 'link',
    envelope: toBase64Url(envelope),
    items: await sealItems(key, id, items),
    ...expiryField(expiresAt),
    ...(await ownerFields(key, id, updates)),
    ...(locked && { password: { kdf: locked.kdf, proof: toBase64Url(locked.proof) } }),
  })
  return formatShareLink(window.location.origin, id, secret)
}
