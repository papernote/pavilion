import { fromBase64Url, type Bytes } from '../bytes'
import type { ContentSink } from '../content'
import { contexts, type Context } from '../contexts'
import { importAccountKeyPair, type DeviceKeyPair } from '../keyPairs'

interface PasswordVector {
  name: string
  password: string
  salt: string
  m: number
  t: number
  p: number
  master: string
}

export type ContextArgs =
  | { kind: 'vault-key/password' | 'vault-key/recovery'; user_id: string; vault_version: number }
  | { kind: 'account-key'; user_id: string }
  | { kind: 'node-key'; user_id: string; node_id: string }
  | { kind: 'node-meta'; node_id: string }
  | { kind: 'content-key'; node_id: string; content_id: string }
  | { kind: 'link' | 'link-password'; share_id: string }
  | { kind: 'share-owner'; user_id: string; share_id: string }
  | { kind: 'share-item'; share_id: string; node_id: string }
  | { kind: 'device'; user_id: string; device_id: string; vault_version: number }
  | { kind: 'share'; share_id: string; owner_id: string; recipient_id: string }

interface EnvelopeVector {
  name: string
  key: string
  context_args: ContextArgs
  context: string
  nonce?: string
  plaintext?: string
  envelope: string
  error?: string
}

interface HpkeVector {
  name: string
  recipient_private: string
  recipient_public: string
  sender_private?: string
  sender_public: string
  context_args: ContextArgs
  context: string
  plaintext?: string
  envelope: string
  error?: string
}

interface MetadataFields {
  name: string
  mime?: string
  size?: number
  modified?: number
  description?: string
}

interface ContentBase {
  name: string
  content_id: string
  content_key: string
  chunk_size: number
  chunk_count: number
  plaintext_size: number
  manifest: string
}

export interface ContentVector extends ContentBase {
  plaintext_sha256: string
  records: {
    index: number
    nonce: string
    aad: string
    size: number
    sha256: string
    record?: string
  }[]
  root: string
  manifest_nonce: string
  manifest_aad: string
  manifest_plaintext: string
}

export interface Vectors {
  format: string
  version: number
  passwords: PasswordVector[]
  password_params: {
    name: string
    salt_size: number
    m: number
    t: number
    p: number
    valid: boolean
  }[]
  recovery_keys: { name: string; input: string; key: string; display: string }[]
  recovery_keys_invalid: { name: string; input: string }[]
  derived_keys: { name: string; input: string; info: string; output: string }[]
  private_keys: { name: string; private_key: string; valid: boolean; public_key?: string }[]
  envelopes: EnvelopeVector[]
  hpke: HpkeVector[]
  metadata: {
    name: string
    plaintext: string
    fields?: MetadataFields
    unknown?: Record<string, unknown>
    error?: string
  }[]
  codes: { kind: 'account'; account_public_key: string; user_id: string; code: string }[]
  contents: ContentVector[]
  contents_invalid: {
    name: string
    content: string
    order: number[]
    change?:
      | { position: number; op: 'flip'; offset: number }
      | { position: number; op: 'truncate'; size: number }
      | { position: number; op: 'reencrypt'; nonce: string }
    error: string
  }[]
  manifests_invalid: {
    name: string
    content_id: string
    content_key: string
    api_chunk_size: number
    api_chunk_count: number
    envelope: string
    error: string
  }[]
}

export interface Interop {
  format: 'pavilion-interop'
  version: 1
  producer: string
  passwords: PasswordVector[]
  envelopes: EnvelopeVector[]
  hpke: HpkeVector[]
  metadata: {
    name: string
    node_id: string
    node_key: string
    envelope: string
    fields: MetadataFields
  }[]
  contents: (ContentBase & { records: string[] })[]
}

export function buildContext(args: ContextArgs): Context {
  switch (args.kind) {
    case 'vault-key/password':
      return contexts.vaultKeyPassword(args.user_id, args.vault_version)
    case 'vault-key/recovery':
      return contexts.vaultKeyRecovery(args.user_id, args.vault_version)
    case 'account-key':
      return contexts.accountKey(args.user_id)
    case 'node-key':
      return contexts.nodeKey(args.user_id, args.node_id)
    case 'node-meta':
      return contexts.nodeMetadata(args.node_id)
    case 'content-key':
      return contexts.contentKey(args.node_id, args.content_id)
    case 'link':
      return contexts.link(args.share_id)
    case 'link-password':
      return contexts.linkPassword(args.share_id)
    case 'share-owner':
      return contexts.shareOwner(args.user_id, args.share_id)
    case 'share-item':
      return contexts.shareItem(args.share_id, args.node_id)
    case 'device':
      return contexts.device(args.user_id, args.device_id, args.vault_version)
    case 'share':
      return contexts.share(args.share_id, args.owner_id, args.recipient_id)
  }
}

export function patternBytes(size: number): Bytes {
  return new Uint8Array(size).map((_, i) => (i * 31 + Math.floor(i / 256) * 17 + 7) % 256)
}

export async function deviceFromPrivateKey(privateKey: string): Promise<DeviceKeyPair> {
  return { ...(await importAccountKeyPair(fromBase64Url(privateKey))), role: 'device' }
}

export class MemorySink implements ContentSink {
  readonly parts: Bytes[] = []
  completed = false
  aborted = false

  write(plaintext: Bytes): void {
    this.parts.push(plaintext)
  }

  complete(): void {
    this.completed = true
  }

  abort(): void {
    this.aborted = true
  }
}
