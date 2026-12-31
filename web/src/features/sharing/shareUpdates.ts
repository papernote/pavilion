import { useSyncExternalStore } from 'react'
import { nodeStore } from '@/features/files/nodeStore'
import { api, ApiError } from '@/services/api/client'
import type { IncompleteShare, IncompleteSharesResponse, SharedKey } from '@/services/api/types'
import { CryptoError, fromBase64Url, openNodeKey, openShareKeyForOwner, sealSharedNodeKey, toBase64Url } from '@/services/crypto'
import { getVault, onVaultChange, peekVault, type Vault, VaultLockedError } from '@/services/vault/session'
import { withRetry } from '@/utils/retry'

const BATCH = 500

/** The shares that take new files, with how many items could not be added to each. */
export type ShareUpdates = ReadonlyMap<string, number>

export interface AddedItems {
  share: IncompleteShare
  count: number
  /** Name of the first item, or null if it could not be read. */
  name: string | null
}

export interface UpdateResult {
  added: AddedItems[]
  /** Shares that left out more items than before. */
  incomplete: IncompleteShare[]
}

const loadIncomplete = async () => (await withRetry(() => api.get<IncompleteSharesResponse>('/shares/incomplete'), { attempts: 3 })).shares

/** Leaves out what cannot be opened; the server then counts it as missing. */
async function sealMissing(vault: Vault, { id, owner_envelope, items }: IncompleteShare): Promise<SharedKey[]> {
  try {
    const shareKey = await openShareKeyForOwner(vault.vaultKey, fromBase64Url(owner_envelope), vault.userId, id)
    const sealed = items.map(async ({ node_id, key_envelope }) => {
      try {
        const key = await openNodeKey(vault.vaultKey, fromBase64Url(key_envelope), vault.userId, node_id)
        return [{ node_id, key_envelope: toBase64Url(await sealSharedNodeKey(shareKey, key, id, node_id)) }]
      } catch (error) {
        if (error instanceof CryptoError) return []
        throw error
      }
    })
    return (await Promise.all(sealed)).flat()
  } catch (error) {
    if (error instanceof CryptoError) return []
    throw error
  }
}

async function complete(share: IncompleteShare): Promise<AddedItems> {
  const vault = getVault()
  const items = await sealMissing(vault, share)
  let count = 0
  for (let start = 0; start < items.length; start += BATCH) {
    if (peekVault() !== vault) throw new VaultLockedError()
    try {
      const body = { items: items.slice(start, start + BATCH) }
      count += (await withRetry(() => api.post<{ added: number }>(`/shares/${share.id}/items`, body), { attempts: 3 })).added
    } catch (error) {
      // A full storage or a share that ended meanwhile must not keep the others from being completed.
      if (error instanceof ApiError && (error.code === 'quota_exceeded' || error.code === 'not_found')) break
      throw error
    }
  }
  const [first] = items
  const item = count > 0 && first ? await nodeStore.fetchItem(first.node_id).catch(() => null) : null
  return { share, count, name: item?.label ?? null }
}

class ShareUpdater {
  private state: ShareUpdates = new Map()
  private readonly listeners = new Set<() => void>()
  private running: Promise<UpdateResult> | null = null
  private owner: string | undefined

  constructor() {
    onVaultChange(() => {
      const userId = peekVault()?.userId
      if (userId !== this.owner) this.set(new Map())
      this.owner = userId
    })
  }

  readonly getState = () => this.state

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  private set(state: ShareUpdates) {
    this.state = state
    this.listeners.forEach((listener) => listener())
  }

  /** Adds what is new in shared folders, one run after another, because each starts from what the last one left. */
  run(): Promise<UpdateResult> {
    const next = (this.running ?? Promise.resolve()).then(this.update, this.update)
    this.running = next
    return next
  }

  private readonly update = async (): Promise<UpdateResult> => {
    let shares = await loadIncomplete()
    const added: AddedItems[] = []
    for (const share of shares) {
      if (share.items.length === 0) continue
      const result = await complete(share)
      if (result.count > 0) added.push(result)
    }
    if (added.length > 0) shares = await loadIncomplete()
    const before = this.state
    this.set(new Map(shares.map(({ id, missing }) => [id, missing])))
    return { added, incomplete: shares.filter(({ id, missing }) => missing > (before.get(id) ?? 0)) }
  }
}

export const shareUpdater = new ShareUpdater()

export const useShareUpdates = (): ShareUpdates => useSyncExternalStore(shareUpdater.subscribe, shareUpdater.getState)
