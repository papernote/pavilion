import { t } from '@/i18n'
import type { Node } from '@/services/api/types'
import {
  fromBase64Url,
  openMetadata,
  openNodeKey,
  UnsupportedAlgorithmError,
  UnsupportedVersionError,
  type NodeKey,
  type NodeMetadata,
} from '@/services/crypto'
import type { Vault } from '@/services/vault/session'
import { toDisplayName } from './names'

interface ItemBase {
  id: string
  kind: Node['kind']
  parentId: string | null
  node: Node
  /** Safe to show; use meta.name for the exact name. */
  label: string
  size: number | null
  modified: number
  /** Set for a password-protected vault, which is listed like a folder but is no node of the server. */
  safe?: { isOpen: boolean }
}

export interface ReadableItem extends ItemBase {
  readable: true
  key: NodeKey
  meta: NodeMetadata
}

export interface UnreadableItem extends ItemBase {
  readable: false
  problem: 'damaged' | 'unsupported'
}

export type FileItem = ReadableItem | UnreadableItem

// Record overhead: a 12 byte nonce and a 16 byte tag.
const plaintextSize = ({ content }: Node) =>
  content ? Math.max(0, content.encrypted_size - content.chunk_count * 28) : null

export async function decryptNode(vault: Vault, node: Node): Promise<FileItem> {
  const base = { id: node.id, kind: node.kind, parentId: node.parent_id, node, size: plaintextSize(node) }
  try {
    const key = await openNodeKey(vault.vaultKey, fromBase64Url(node.key_envelope), vault.userId, node.id)
    const meta = await openMetadata(key, fromBase64Url(node.meta_envelope), node.id)
    return {
      ...base,
      readable: true,
      key,
      meta,
      label: toDisplayName(meta.name),
      modified: meta.modified ?? node.updated_at,
    }
  } catch (error) {
    const unsupported = error instanceof UnsupportedVersionError || error instanceof UnsupportedAlgorithmError
    return {
      ...base,
      readable: false,
      problem: unsupported ? 'unsupported' : 'damaged',
      // Items stay in memory, so the text has to follow a change of the language.
      get label() {
        return node.kind === 'folder' ? t('files.unreadableFolder') : t('files.unreadableFile')
      },
      modified: node.updated_at,
    }
  }
}

/** Spreading alone would freeze the translated label of an unreadable item. */
export function updateItem(item: FileItem, changes: Partial<Omit<ItemBase, 'label'>>): FileItem {
  return item.readable ? { ...item, ...changes } : { ...item, ...changes, get label() { return item.label } }
}

export const isReadable = (item: FileItem): item is ReadableItem => item.readable
