import { api, ApiError } from '@/services/api/client'
import type { PublicShare, Timestamp } from '@/services/api/types'
import {
  DecryptionError,
  fromBase64Url,
  openShareKeyFromLink,
  parseLinkFragment,
  type LinkSecret,
  type ShareKey,
} from '@/services/crypto'
import { isUnsupported, openSharedItems, type SharedEntry } from './sharedItems'

export type PublicShareResult =
  | { status: 'ready'; entries: SharedEntry[]; expiresAt: Timestamp | null }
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

export async function openPublicShare(id: string, fragment: string | null, signal: AbortSignal): Promise<PublicShareResult> {
  const secret = parseSecret(id, fragment)
  if (!secret) return { status: 'incomplete' }
  let share: PublicShare
  try {
    share = await api.get<PublicShare>(`/public/shares/${id}`, { signal })
  } catch (error) {
    if (error instanceof ApiError && (error.code === 'gone' || error.code === 'not_found')) return { status: 'gone' }
    throw error
  }
  let key: ShareKey
  try {
    key = await openShareKeyFromLink(secret, fromBase64Url(share.envelope), id)
  } catch (error) {
    if (isUnsupported(error)) return { status: 'unsupported' }
    return { status: error instanceof DecryptionError ? 'wrong-secret' : 'damaged' }
  }
  const entries = await openSharedItems(key, share.items, { shareId: id, createdAt: Date.now(), path: `/public/shares/${id}` })
  if (entries.some(({ item }) => item.readable)) return { status: 'ready', entries, expiresAt: share.expires_at }
  const [first] = entries
  return { status: first && !first.item.readable ? first.item.problem : 'damaged' }
}
