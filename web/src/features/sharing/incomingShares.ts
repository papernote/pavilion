import { api } from '@/services/api/client'
import type { IncomingShare } from '@/services/api/types'
import { accountFingerprint, DecryptionError, fromBase64Url, openShareKeyFromUser } from '@/services/crypto'
import type { Vault } from '@/services/vault/session'
import { isUnsupported, openSharedItems, type SharedEntry } from './sharedItems'

export type IncomingProblem = 'not-authentic' | 'unsupported' | 'damaged'

export interface IncomingEntry {
  share: IncomingShare
  /** Null when the server sent an unusable key. */
  fingerprint: string | null
  opened: SharedEntry[] | IncomingProblem
}

async function open(vault: Vault, share: IncomingShare): Promise<SharedEntry[] | IncomingProblem> {
  const { id, owner } = share
  try {
    // HPKE Auth opens only what the holder of the owner's private key sealed for this account and share.
    const key = await openShareKeyFromUser(vault.accountKeyPair, fromBase64Url(owner.public_key), fromBase64Url(share.envelope), {
      shareId: id,
      ownerId: owner.id,
      recipientId: vault.userId,
    })
    const entries = await openSharedItems(key, share.items, { shareId: id, createdAt: share.created_at, path: `/shares/${id}` })
    if (entries.some(({ item }) => item.readable)) return entries
    const [first] = entries
    return first && !first.item.readable ? first.item.problem : 'damaged'
  } catch (error) {
    if (isUnsupported(error)) return 'unsupported'
    return error instanceof DecryptionError ? 'not-authentic' : 'damaged'
  }
}

async function fingerprintOf({ owner }: IncomingShare): Promise<string | null> {
  try {
    return await accountFingerprint(owner.id, fromBase64Url(owner.public_key))
  } catch {
    return null
  }
}

/** Opens only the top level of each share. */
export async function loadIncomingShares(vault: Vault, signal: AbortSignal): Promise<IncomingEntry[]> {
  const { shares } = await api.get<{ shares: IncomingShare[] }>('/shares/incoming', { signal })
  return Promise.all(
    shares.map(async (share) => {
      const [fingerprint, opened] = await Promise.all([fingerprintOf(share), open(vault, share)])
      return { share, fingerprint, opened }
    }),
  )
}

/** Opens everything in a share, which must still come from the key that the user saw in the list. */
export async function loadSharedItems(vault: Vault, known: IncomingShare, signal?: AbortSignal): Promise<SharedEntry[] | IncomingProblem> {
  const share = await api.get<IncomingShare>(`/shares/${known.id}`, signal ? { signal } : {})
  return open(vault, { ...share, id: known.id, owner: known.owner })
}
