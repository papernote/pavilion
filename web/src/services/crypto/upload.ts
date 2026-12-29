import { equalBytes, sha256, utf8, type Bytes } from './bytes'
import { contentLayout, DEFAULT_CHUNK_SIZE, type ContentLayout } from './content'
import { contexts, newId } from './contexts'
import { openEnvelope, sealEnvelope } from './envelope'
import { CryptoError } from './errors'
import { generateContentKey, importAesKey, type ContentKey, type NodeKey, type VaultKey } from './keys'
import { openContentKey, openNodeKey, sealContentKey, sealNodeKey, type VaultScope } from './vault'

export interface UploadSource {
  size: number
  modified: number
}

/** A copy of the version that an upload replaces, until it is in the trash. */
export interface ReplacedCopy {
  id: string
  parentId: string | null
  contentId: string
}

/** Safe to persist: both keys are sealed, directly or through the node key, under the vault key. */
export interface UploadState {
  userId: string
  contentId: string
  nodeId: string
  vaultVersion: number
  chunkSize: number
  sourceSize: number
  sourceModified: number
  nodeKeyEnvelope: Bytes
  contentKeyEnvelope: Bytes
  replaced?: ReplacedCopy
}

export interface PreparedUpload {
  state: UploadState
  layout: ContentLayout
  nodeKey: NodeKey
  contentKey: ContentKey
}

export async function prepareUpload(
  vault: VaultKey,
  scope: VaultScope,
  node: { id: string; key: NodeKey },
  source: UploadSource,
  chunkSize = DEFAULT_CHUNK_SIZE,
): Promise<PreparedUpload> {
  const layout = contentLayout(newId(), source.size, chunkSize)
  const contentKey = generateContentKey()
  const state: UploadState = {
    userId: scope.userId,
    contentId: layout.contentId,
    nodeId: node.id,
    vaultVersion: scope.vaultVersion,
    chunkSize,
    sourceSize: source.size,
    sourceModified: source.modified,
    nodeKeyEnvelope: await sealNodeKey(vault, node.key, scope.userId, node.id),
    contentKeyEnvelope: await sealContentKey(node.key, contentKey, node.id, layout.contentId),
  }
  return { state, layout, nodeKey: node.key, contentKey }
}

/** Returns null when the upload must be abandoned and restarted with a new content ID. */
export async function resumeUpload(
  vault: VaultKey,
  scope: VaultScope,
  state: UploadState,
  source: UploadSource,
): Promise<PreparedUpload | null> {
  const { userId, nodeId, contentId } = state
  if (
    userId !== scope.userId ||
    state.vaultVersion !== scope.vaultVersion ||
    state.sourceSize !== source.size ||
    state.sourceModified !== source.modified
  ) {
    return null
  }
  try {
    const layout = contentLayout(contentId, state.sourceSize, state.chunkSize)
    const nodeKey = await openNodeKey(vault, state.nodeKeyEnvelope, userId, nodeId)
    const contentKey = await openContentKey(nodeKey, state.contentKeyEnvelope, nodeId, contentId)
    return { state, layout, nodeKey, contentKey }
  } catch (error) {
    if (error instanceof CryptoError) return null
    throw error
  }
}

/** Remembers what was uploaded, because a file can change without a new size or date. */
export async function sealPlaintextHash(nodeKey: NodeKey, contentId: string, index: number, plaintext: Bytes): Promise<Bytes> {
  const aad = utf8(contexts.localChunk(contentId, index))
  return sealEnvelope(await importAesKey(nodeKey), aad, await sha256(plaintext))
}

export async function matchesPlaintextHash(
  nodeKey: NodeKey,
  contentId: string,
  index: number,
  sealed: Bytes,
  plaintext: Bytes,
): Promise<boolean> {
  try {
    const aad = utf8(contexts.localChunk(contentId, index))
    return equalBytes(await openEnvelope(await importAesKey(nodeKey), aad, sealed), await sha256(plaintext))
  } catch (error) {
    if (error instanceof CryptoError) return false
    throw error
  }
}

/** A chunk counts as done only when the server has it and its hash was stored locally. */
export function pendingChunks(
  layout: ContentLayout,
  localHashes: ReadonlyMap<number, Bytes>,
  received: readonly number[],
): number[] {
  const onServer = new Set(received)
  return Array.from({ length: layout.chunkCount }, (_, index) => index).filter(
    (index) => !localHashes.has(index) || !onServer.has(index),
  )
}
