import { api, ApiError } from '@/services/api/client'
import { toBase64Url, type Bytes } from '@/services/crypto'
import type { Authorize } from './sharedItems'

/** Proves the password of a link, and does so again when the server has ended the access. */
export function linkAccess(id: string, proof: Bytes): Authorize {
  let access: Promise<string> | null = null

  const unlock = () => {
    const current = api.post<{ access: string }>(`/public/shares/${id}/unlock`, { proof: toBase64Url(proof) }).then((answer) => answer.access)
    access = current
    current.catch(() => forget(current))
    return current
  }
  const forget = (used: Promise<string>) => {
    if (access === used) access = null
  }

  return async (request) => {
    const used = access ?? unlock()
    try {
      return await request({ 'X-Link-Access': await used })
    } catch (error) {
      if (!(error instanceof ApiError) || error.code !== 'unauthorized') throw error
      forget(used)
      return request({ 'X-Link-Access': await (access ?? unlock()) })
    }
  }
}
