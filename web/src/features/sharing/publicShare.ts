import { api, ApiError } from '@/services/api/client'
import type { LockedShare, PublicShare, Timestamp } from '@/services/api/types'
import {
  DecryptionError,
  deriveLinkPasswordKeys,
  fromBase64Url,
  openShareKeyFromLink,
  openShareKeyFromLinkPassword,
  parseLinkFragment,
  type Bytes,
  type Kdf,
  type LinkSecret,
  type ShareKey,
} from '@/services/crypto'
import { linkAccess } from './linkAccess'
import { type Authorize, isUnsupported, openSharedItems, type SharedEntry, withoutAccess } from './sharedItems'

export type PublicShareResult =
  | { status: 'ready'; entries: SharedEntry[]; expiresAt: Timestamp | null }
  /** The visitor has to enter a password first. */
  | { status: 'locked'; kdf: Kdf }
  /** The secret is missing or malformed. */
  | { status: 'incomplete' }
  /** The secret does not open this share. */
  | { status: 'wrong-secret' }
  | { status: 'unsupported' }
  | { status: 'damaged' }
  /** Expired, revoked, disabled or never created; the server does not tell which. */
  | { status: 'gone' }

function parseSecret(id: string, fragment: string | null): LinkSecret | null {
  if (!fragment || !/^[0-9a-f]{32}$/.test(id)) return null
  try {
    return parseLinkFragment(fragment)
  } catch {
    return null
  }
}

async function open(id: string, openKey: (envelope: Bytes) => Promise<ShareKey>, authorize: Authorize, signal?: AbortSignal): Promise<PublicShareResult> {
  const path = `/public/shares/${id}`
  let share: PublicShare | LockedShare
  try {
    share = await authorize((headers) => api.get<PublicShare | LockedShare>(path, { headers, ...(signal && { signal }) }))
  } catch (error) {
    if (error instanceof ApiError && (error.code === 'gone' || error.code === 'not_found')) return { status: 'gone' }
    throw error
  }
  if ('kdf' in share) return { status: 'locked', kdf: share.kdf }
  let key: ShareKey
  try {
    key = await openKey(fromBase64Url(share.envelope))
  } catch (error) {
    if (isUnsupported(error)) return { status: 'unsupported' }
    return { status: error instanceof DecryptionError ? 'wrong-secret' : 'damaged' }
  }
  const entries = await openSharedItems(key, share.items, { shareId: id, createdAt: Date.now(), path, authorize })
  if (entries.some(({ item }) => item.readable)) return { status: 'ready', entries, expiresAt: share.expires_at }
  const [first] = entries
  return { status: first && !first.item.readable ? first.item.problem : 'damaged' }
}

export async function openPublicShare(id: string, fragment: string | null, signal: AbortSignal): Promise<PublicShareResult> {
  const secret = parseSecret(id, fragment)
  if (!secret) return { status: 'incomplete' }
  return open(id, (envelope) => openShareKeyFromLink(secret, envelope, id), withoutAccess, signal)
}

/** Rejects with the error code forbidden for a wrong password. */
export async function unlockPublicShare(id: string, fragment: string | null, kdf: Kdf, password: string): Promise<PublicShareResult> {
  const secret = parseSecret(id, fragment)
  if (!secret) return { status: 'incomplete' }
  const { wrapKey, proof } = await deriveLinkPasswordKeys(secret, password, kdf)
  return open(id, (envelope) => openShareKeyFromLinkPassword(wrapKey, envelope, id), linkAccess(id, proof))
}
