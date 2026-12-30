import { type PlainMessageKey, t } from '@/i18n'
import { splitName } from './names'
import type { FileItem } from './item'

export type FileCategory =
  | 'folder' | 'image' | 'video' | 'audio' | 'pdf' | 'document' | 'spreadsheet' | 'presentation' | 'archive' | 'code'
  | 'text' | 'file' | 'unreadable' | 'locked-vault' | 'open-vault'

export interface FileType {
  category: FileCategory
  label: string
}

interface KnownType {
  category: FileCategory
  label: PlainMessageKey
  mime?: string
}

const byExtension: Record<string, KnownType> = {}

function register(category: FileCategory, label: PlainMessageKey, extensions: Record<string, string>) {
  for (const [extension, mime] of Object.entries(extensions)) {
    byExtension[extension] = { category, label, ...(mime && { mime }) }
  }
}

register('image', 'files.typeImage', {
  png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp', avif: 'image/avif',
  bmp: 'image/bmp', svg: 'image/svg+xml', heic: 'image/heic', tif: 'image/tiff', tiff: 'image/tiff',
})
register('video', 'files.typeVideo', {
  mp4: 'video/mp4', m4v: 'video/mp4', webm: 'video/webm', ogv: 'video/ogg', mov: 'video/quicktime', mkv: 'video/x-matroska',
  avi: 'video/x-msvideo',
})
register('audio', 'files.typeAudio', {
  mp3: 'audio/mpeg', m4a: 'audio/mp4', aac: 'audio/aac', ogg: 'audio/ogg', opus: 'audio/ogg', flac: 'audio/flac',
  wav: 'audio/wav', weba: 'audio/webm',
})
register('pdf', 'files.typePdf', { pdf: 'application/pdf' })
register('document', 'files.typeDocument', {
  doc: 'application/msword', odt: 'application/vnd.oasis.opendocument.text', rtf: 'application/rtf',
  docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
})
register('spreadsheet', 'files.typeSpreadsheet', {
  xls: 'application/vnd.ms-excel', ods: 'application/vnd.oasis.opendocument.spreadsheet', csv: 'text/csv',
  xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
})
register('presentation', 'files.typePresentation', {
  ppt: 'application/vnd.ms-powerpoint', odp: 'application/vnd.oasis.opendocument.presentation',
  pptx: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
})
register('archive', 'files.typeArchive', {
  zip: 'application/zip', gz: 'application/gzip', tgz: 'application/gzip', tar: 'application/x-tar',
  '7z': 'application/x-7z-compressed', rar: 'application/vnd.rar', xz: 'application/x-xz', zst: 'application/zstd',
})
register('text', 'files.typeText', { txt: 'text/plain', log: 'text/plain', md: 'text/markdown' })
register('code', 'files.typeCode', {
  json: 'application/json', html: 'text/html', xml: 'application/xml', js: 'text/plain', ts: 'text/plain',
  tsx: 'text/plain', jsx: 'text/plain', css: 'text/plain', go: 'text/plain', py: 'text/plain', rs: 'text/plain',
  java: 'text/plain', c: 'text/plain', h: 'text/plain', cpp: 'text/plain', sh: 'text/plain', sql: 'text/plain',
  yaml: 'text/plain', yml: 'text/plain', toml: 'text/plain',
})

const byMimeGroup: Record<string, KnownType> = {
  image: { category: 'image', label: 'files.typeImage' },
  video: { category: 'video', label: 'files.typeVideo' },
  audio: { category: 'audio', label: 'files.typeAudio' },
  text: { category: 'text', label: 'files.typeText' },
}

const extensionOf = (name: string) => splitName(name).extension.slice(1).toLowerCase()
const lookup = (name: string) => {
  const extension = extensionOf(name)
  return Object.hasOwn(byExtension, extension) ? byExtension[extension] : undefined
}

/** The type comes from whoever encrypted the file, so it can also be the name of an object property. */
const lookupMime = (mime = '') => {
  const group = mime.split('/', 1)[0]?.toLowerCase() ?? ''
  return Object.hasOwn(byMimeGroup, group) ? byMimeGroup[group] : undefined
}

export function fileType(item: FileItem): FileType {
  if (!item.readable) return { category: 'unreadable', label: t('files.typeUnreadable') }
  if (item.safe?.isOpen) return { category: 'open-vault', label: t('safes.typeUnlocked') }
  if (item.safe) return { category: 'locked-vault', label: t('safes.typeLocked') }
  if (item.kind === 'folder') return { category: 'folder', label: t('files.typeFolder') }
  const known = lookup(item.meta.name) ?? lookupMime(item.meta.mime)
  if (known) return { category: known.category, label: t(known.label) }
  const extension = extensionOf(item.label).toUpperCase()
  return { category: 'file', label: extension ? t('files.typeExtension', { extension }) : t('files.typeFile') }
}

export const categoryOf = (name: string): FileCategory => lookup(name)?.category ?? 'file'

/** Prefers the extension, because browsers report TypeScript sources as video, for example. */
export const mimeOf = (file: File) => lookup(file.name)?.mime ?? (file.type || 'application/octet-stream')
