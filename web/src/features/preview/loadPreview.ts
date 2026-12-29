import { readBlob, readFirstChunk, type RemoteFile } from '@/features/files/remoteFile'
import { safePreview, type PreviewKind } from '@/services/crypto'

const MB = 1024 * 1024
const TEXT_LIMIT = 512 * 1024

export type PreviewSize = 'panel' | 'viewer'

/** Previews are held in memory, so larger files have to be downloaded instead. */
export const previewLimits: Record<PreviewSize, Record<Exclude<PreviewKind, 'text'>, number>> = {
  panel: { image: 25 * MB, pdf: 25 * MB, audio: 25 * MB, video: 25 * MB },
  viewer: { image: 100 * MB, pdf: 200 * MB, audio: 300 * MB, video: 500 * MB },
}

export type LoadedPreview =
  | { kind: 'text'; text: string; truncated: boolean }
  | { kind: Exclude<PreviewKind, 'text'>; blob: Blob }

export type PreviewSupport = { kind: PreviewKind } | { kind: null; reason: 'type' | 'size' }

export function previewSupport(file: RemoteFile, size: PreviewSize): PreviewSupport {
  const { kind } = safePreview(file.mime)
  if (!kind) return { kind: null, reason: 'type' }
  if (kind !== 'text' && file.size > previewLimits[size][kind]) return { kind: null, reason: 'size' }
  return { kind }
}

export async function loadPreview(
  file: RemoteFile,
  kind: PreviewKind,
  signal: AbortSignal,
  onProgress?: (bytes: number) => void,
): Promise<LoadedPreview> {
  if (kind === 'text') {
    const isPartial = file.content.chunkCount > 1
    const bytes = isPartial
      ? await readFirstChunk(file, signal)
      : new Uint8Array(await (await readBlob(file, 'text/plain', file.size, { signal })).arrayBuffer())
    const text = new TextDecoder().decode(bytes.subarray(0, TEXT_LIMIT))
    return { kind, text, truncated: isPartial || bytes.length > TEXT_LIMIT }
  }
  const { blobType } = safePreview(file.mime)
  const blob = await readBlob(file, blobType, previewLimits.viewer[kind], { signal, ...(onProgress && { onProgress }) })
  return { kind, blob }
}
