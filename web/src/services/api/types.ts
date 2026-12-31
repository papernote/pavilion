import type { Kdf } from '@/services/crypto'

/** Base64url without padding. */
type EncodedBytes = string
/** Unix milliseconds. */
export type Timestamp = number

export type { Kdf }

export type Role = 'admin' | 'user'

export interface User {
  id: string
  username: string
  role: Role
  /** 0 means unlimited. */
  quota_bytes: number
  used_bytes: number
}

/** The account is deleted at due_at unless an administrator cancels it. */
export interface ScheduledDeletion {
  scheduled_by: string
  scheduled_at: Timestamp
  due_at: Timestamp
}

export interface SessionUser extends User {
  /** 0 keeps the trash forever. */
  trash_days: number
  trash_never_allowed: boolean
  deletion: ScheduledDeletion | null
}

export interface Device {
  id: string
  name: string
  kind: 'web' | 'cli'
  public_key: EncodedBytes
  created_at: Timestamp
  last_seen_at: Timestamp
  last_ip: string
  current: boolean
}

export interface NewDevice {
  id: string
  name: string
  public_key: EncodedBytes
  envelope: EncodedBytes
}

export interface SessionVault {
  version: number
  kdf: Kdf
  /** Empty unless this answer follows a proof of the password. */
  password_envelope: EncodedBytes
  /** The first 14 bytes and the SHA-256 of the password envelope. */
  password_check: EncodedBytes
  /** Empty while the session has no device. */
  device_envelope: EncodedBytes
  account_private_envelope: EncodedBytes
}

export interface Session {
  user: SessionUser
  csrf_token: string
  account_public_key: EncodedBytes
  device: Device | null
  /** Null without a device, unless this answer follows a proof of the password. */
  vault: SessionVault | null
}

export interface Content {
  id: string
  encrypted_size: number
  chunk_size: number
  chunk_count: number
  key_envelope: EncodedBytes
  manifest_envelope: EncodedBytes
}

export interface Node {
  id: string
  parent_id: string | null
  kind: 'file' | 'folder'
  key_envelope: EncodedBytes
  meta_envelope: EncodedBytes
  content: Content | null
  starred: boolean
  revision: number
  created_at: Timestamp
  updated_at: Timestamp
  trashed_at: Timestamp | null
}

export interface Share {
  id: string
  /** The shared items whose folder is not part of the share. */
  node_ids: string[]
  item_count: number
  type: 'user' | 'link'
  recipient: { id: string; username: string } | null
  created_at: Timestamp
  expires_at: Timestamp | null
  /** Only sent for links that need a password. */
  has_password?: true
  /** Only sent for shares that take new files in their folders. */
  updates?: true
}

export interface AccountEvent {
  id: string | number
  at: Timestamp
  user_id: string | null
  username: string | null
  type: string
  ip: string
  detail: string
}

export interface ServerStatus {
  initialized: boolean
  registration_open: boolean
  version: string
}

export interface PreloginResponse {
  kdf: Kdf
}

export interface RegisterRequest {
  user_id: string
  username: string
  setup_token?: string
  invite?: string
  kdf: Kdf
  auth_key: EncodedBytes
  vault_password_envelope: EncodedBytes
  vault_recovery_envelope: EncodedBytes
  recovery_auth: EncodedBytes
  account_public_key: EncodedBytes
  account_private_envelope: EncodedBytes
  device: NewDevice
}

export interface LoginRequest {
  username: string
  auth_key: EncodedBytes
  /** Only for accounts with two-factor sign-in. */
  totp_code?: string
}

export interface PasskeyChallenge {
  challenge_id: string
  options: unknown
}

export interface RecoveryStartResponse {
  recovery_token: string
  user_id: string
  vault_version: number
  vault_recovery_envelope: EncodedBytes
  account_public_key: EncodedBytes
  account_private_envelope: EncodedBytes
}

export interface RecoveryFinishRequest {
  recovery_token: string
  vault_version: number
  kdf: Kdf
  auth_key: EncodedBytes
  vault_password_envelope: EncodedBytes
  vault_recovery_envelope: EncodedBytes
  recovery_auth: EncodedBytes
  device: NewDevice
}

export interface ChangePasswordRequest {
  current_auth_key: EncodedBytes
  vault_version: number
  kdf: Kdf
  auth_key: EncodedBytes
  vault_password_envelope: EncodedBytes
}

export interface ReplaceRecoveryRequest {
  current_auth_key: EncodedBytes
  vault_version: number
  vault_recovery_envelope: EncodedBytes
  recovery_auth: EncodedBytes
}

export interface AccountSession {
  id: string
  created_at: Timestamp
  last_seen_at: Timestamp
  ip: string
  user_agent: string
  current: boolean
}

export interface Passkey {
  id: string
  name: string
  created_at: Timestamp
  last_used_at: Timestamp | null
}

export interface AddDeviceRequest {
  current_auth_key: EncodedBytes
  vault_version: number
  device: NewDevice
}

export interface EnableTotpRequest {
  current_auth_key: EncodedBytes
  secret: EncodedBytes
  code: string
}

export interface NodeKeyEnvelope {
  id: string
  key_envelope: EncodedBytes
}

/** The part of a safe that is sealed under the vault key; the interface calls a safe a vault. */
export interface SafeHeaderEnvelope {
  id: string
  header: EncodedBytes
}

export interface Safe extends SafeHeaderEnvelope {
  revision: number
}

export interface SafeWithIndex extends Safe {
  index_envelope: EncodedBytes
}

export interface SafesResponse {
  safes: Safe[]
  /** 0 means no limit; the server cannot check it for files in a safe. */
  max_file_bytes: number
}

export interface CreateSafeRequest extends SafeHeaderEnvelope {
  vault_version: number
  index_envelope: EncodedBytes
}

export interface ReplaceSafeHeaderRequest {
  previous: EncodedBytes
  header: EncodedBytes
}

export interface SaveSafeIndexRequest {
  revision: number
  index_envelope: EncodedBytes
  /** IDs of stored blocks that the new index refers to for the first time. */
  add: string[]
  /** IDs of blocks that it no longer refers to. */
  remove: string[]
}

export interface DeleteExactRequest {
  /** Folders come after everything below them. */
  nodes: { id: string; revision: number }[]
}

export interface VaultKeysResponse {
  version: number
  safes: SafeHeaderEnvelope[]
  /** Keys of the shares that take new files, sealed for their owner. */
  shares: NodeKeyEnvelope[]
  /** Includes trashed nodes. */
  nodes: NodeKeyEnvelope[]
}

/** The hash of the header that was sealed again, so that a newer one is not overwritten. */
export interface SafeReplacement extends SafeHeaderEnvelope {
  previous_sha256: EncodedBytes
}

export interface RotateVaultRequest {
  current_auth_key: EncodedBytes
  from_version: number
  safes: SafeReplacement[]
  shares: NodeKeyEnvelope[]
  nodes: NodeKeyEnvelope[]
  device_envelope: EncodedBytes
  kdf: Kdf
  auth_key: EncodedBytes
  vault_password_envelope: EncodedBytes
  vault_recovery_envelope: EncodedBytes
  recovery_auth: EncodedBytes
  account_private_envelope: EncodedBytes
}

export type NodeView = 'recent' | 'starred' | 'trash' | 'shared' | 'all'

export interface NodesResponse {
  nodes: Node[]
}

export interface FolderSizesResponse {
  sizes: { id: string; size: number }[]
}

export interface CreateFolderRequest {
  id: string
  parent_id: string | null
  vault_version: number
  key_envelope: EncodedBytes
  meta_envelope: EncodedBytes
}

export interface PatchNodeRequest {
  revision: number
  meta_envelope?: EncodedBytes
  /** Null moves to the root; leave it out to keep the parent. */
  parent_id?: string | null
  starred?: boolean
}

export interface CopyNodeRequest {
  id: string
  parent_id: string | null
  content_id: string
  vault_version: number
  key_envelope: EncodedBytes
  meta_envelope: EncodedBytes
  content_key_envelope: EncodedBytes
}

export interface CreateUploadRequest {
  content_id: string
  node_id: string
  parent_id: string | null
  chunk_size: number
  chunk_count: number
  encrypted_size: number
}

export interface Upload extends CreateUploadRequest {
  received: number[]
  expires_at: Timestamp
}

export interface CommitUploadRequest {
  records_root: EncodedBytes
  /** For new nodes, together with vault_version. */
  key_envelope?: EncodedBytes
  vault_version?: number
  meta_envelope: EncodedBytes
  content_key_envelope: EncodedBytes
  manifest_envelope: EncodedBytes
  /** For existing nodes. */
  revision?: number
}

export interface LinkPolicy {
  enabled: boolean
  /** 0 means no limit. */
  max_ttl_days: number
}

export interface SharesResponse {
  shares: Share[]
  link_policy: LinkPolicy
}

export interface UserLookup {
  id: string
  username: string
  public_key: EncodedBytes
}

export interface CreateShareRequest {
  id: string
  type: Share['type']
  recipient_id?: string
  envelope: EncodedBytes
  items: SharedKey[]
  expires_at?: Timestamp
  password?: { kdf: Kdf; proof: EncodedBytes }
  /** Makes the share take new files, together with vault_version. */
  owner_envelope?: EncodedBytes
  vault_version?: number
}

export interface SharedKey {
  node_id: string
  key_envelope: EncodedBytes
}

/** A share that takes new files, with those that its owner still has to add. */
export interface IncompleteShare extends Pick<Share, 'id' | 'type' | 'recipient'> {
  owner_envelope: EncodedBytes
  /** All of them; items holds only what still fits. */
  missing: number
  /** Sealed under the vault key. */
  items: SharedKey[]
}

export interface IncompleteSharesResponse {
  shares: IncompleteShare[]
}

export interface SharedItem {
  node_id: string
  /** Null unless the folder is part of the share. */
  parent_id: string | null
  kind: Node['kind']
  key_envelope: EncodedBytes
  meta_envelope: EncodedBytes
  content: Content | null
}

export interface IncomingShare {
  id: string
  owner: UserLookup
  envelope: EncodedBytes
  /** The list of shares holds only the top level; a single share holds everything. */
  items: SharedItem[]
  file_count: number
  created_at: Timestamp
  expires_at: Timestamp | null
}

/** All that a link with a password shows before the password is proven. */
export interface LockedShare {
  id: string
  kdf: Kdf
}

export interface PublicShare {
  id: string
  envelope: EncodedBytes
  items: SharedItem[]
  expires_at: Timestamp | null
}

export type TokenScope =
  'files:read' | 'files:write' | 'files:delete' | 'folders:write' | 'shares:read' | 'shares:write'

export interface Token {
  id: string
  name: string
  scopes: TokenScope[]
  created_at: Timestamp
  expires_at: Timestamp | null
  last_used_at: Timestamp | null
  device_id: string | null
  user: { id: string; username: string }
}

export interface TokensResponse {
  external_api_enabled: boolean
  tokens: Token[]
}

export interface CreateTokenRequest {
  name: string
  scopes: TokenScope[]
  expires_at?: Timestamp
}

export interface CreatedToken {
  token: Token
  secret: string
}

export interface AdminStatus {
  version: string
  go_version: string
  uptime_seconds: number
  schema_version: number
  users: number
  nodes: number
  stored_bytes: number
  scheduled_deletions: number
  disk_free_bytes: number
  disk_total_bytes: number
  tls_not_after: Timestamp | null
}

export interface AdminUser extends User {
  disabled: boolean
  created_at: Timestamp
  last_login_at: Timestamp | null
  deletion: ScheduledDeletion | null
}

/** What deleting an account destroys; files in vaults cannot be counted. */
export interface AccountLoss {
  files: number
  folders: number
  vaults: number
  used_bytes: number
}

export interface ScheduleDeletionRequest {
  current_auth_key: EncodedBytes
  username: string
}

export interface Invite {
  id: string
  created_by: string
  created_at: Timestamp
  expires_at: Timestamp | null
  /** Username of the account created with it. */
  used_by: string | null
}

export interface CreatedInvite {
  id: string
  code: string
  expires_at: Timestamp | null
}

export interface ServerSettings {
  external_api_enabled: boolean
  registration_open: boolean
  public_links_enabled: boolean
  max_link_ttl_days: number
  default_quota_bytes: number
  max_file_bytes: number
  backup_interval_hours: number
  backup_keep: number
  trash_never_allowed: boolean
  trash_quota_percent: number
}

export interface UsageDay {
  day: string
  requests: number
  denied: number
}

export interface ApiUsage {
  days: UsageDay[]
  recent: {
    at: Timestamp
    token_id: string | null
    username: string | null
    method: string
    route: string
    status: number
    ip: string
  }[]
}

export interface Backup {
  name: string
  size: number
  created_at: Timestamp
}
