export type PreviewKind = 'image' | 'audio' | 'video' | 'pdf' | 'text'

export const DOWNLOAD_MIME = 'application/octet-stream'

const PREVIEWS = new Map<string, PreviewKind>([
  ['image/png', 'image'],
  ['image/jpeg', 'image'],
  ['image/gif', 'image'],
  ['image/webp', 'image'],
  ['image/avif', 'image'],
  ['image/bmp', 'image'],
  ['audio/mpeg', 'audio'],
  ['audio/mp4', 'audio'],
  ['audio/aac', 'audio'],
  ['audio/ogg', 'audio'],
  ['audio/flac', 'audio'],
  ['audio/wav', 'audio'],
  ['audio/webm', 'audio'],
  ['video/mp4', 'video'],
  ['video/webm', 'video'],
  ['video/ogg', 'video'],
  ['application/pdf', 'pdf'],
  ['text/plain', 'text'],
  ['text/markdown', 'text'],
  ['text/csv', 'text'],
  ['application/json', 'text'],
])

export interface SafePreview {
  kind: PreviewKind | null
  /** The only type a Blob of this file may be given. */
  blobType: string
}

export function safePreview(mime: string | undefined): SafePreview {
  const type = (mime ?? '').split(';', 1)[0]?.trim().toLowerCase() ?? ''
  const kind = PREVIEWS.get(type)
  if (!kind) return { kind: null, blobType: DOWNLOAD_MIME }
  return { kind, blobType: kind === 'text' ? 'text/plain' : type }
}
