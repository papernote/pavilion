import { fromBase64Url, openMetadata, sealMetadata, toBase64Url, type NodeKey, type NodeMetadata } from '@/services/crypto'

export interface UploadDetails {
  metadata: NodeMetadata
  /** Content ID that this upload replaces, or null for a new file. */
  replaces: string | null
}

// The metadata is sealed under the node key, so names of unfinished uploads stay unreadable on disk.
const PREFIX = 'pavilion-upload-'

export async function saveUploadDetails(contentId: string, nodeId: string, key: NodeKey, details: UploadDetails) {
  try {
    const metadata = toBase64Url(await sealMetadata(key, details.metadata, nodeId))
    localStorage.setItem(PREFIX + contentId, `${metadata}.${details.replaces ?? ''}`)
  } catch {
    // Without storage the unfinished upload is listed without its name.
  }
}

export async function loadUploadDetails(contentId: string, nodeId: string, key: NodeKey): Promise<UploadDetails | null> {
  const [metadata, replaces] = localStorage.getItem(PREFIX + contentId)?.split('.') ?? []
  if (!metadata) return null
  return { metadata: await openMetadata(key, fromBase64Url(metadata), nodeId), replaces: replaces || null }
}

export function deleteUploadDetails(contentId: string) {
  try {
    localStorage.removeItem(PREFIX + contentId)
  } catch {
    // Nothing was stored.
  }
}
