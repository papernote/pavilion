# Pavilion API v1

JSON over HTTPS. Bytes are base64url without padding, times are Unix milliseconds, IDs are 32 lowercase hex characters. Unknown JSON fields are rejected. Lists are never `null`.

**Retries.** Creating an object with an existing ID owned by the caller and identical fields returns the existing object. Repeating a commit whose content is already the node's current content returns the Node. Any other reuse of an ID is 409.

**`vault_version`.** Where listed, the server compares it with the user's current version in the same transaction and answers 409 on mismatch.

Errors: `{"error":{"code":"not_found","message":"..."}}`. Codes: `bad_request` 400, `unauthorized` 401, `forbidden` 403, `device_required` 403, `totp_required` 403, `totp_invalid` 403, `csrf` 403, `external_api_disabled` 403, `insufficient_scope` 403, `not_found` 404, `conflict` 409, `gone` 410, `too_large` 413, `quota_exceeded` 413, `rate_limited` 429 (with `Retry-After`), `internal` 500. Resources of other users return 404.

## 1. Internal API: `/api/v1`

Cookies, both `Secure; HttpOnly; SameSite=Strict; Path=/`:

- `__Host-pavilion_session`: random 32 bytes; the server stores its SHA-256.
- `__Host-pavilion_device_{userId}`: `{deviceId}.{secret}`, 400 days, renewed at login; the server stores the SHA-256 of the secret. One per user, so accounts can share a browser.

State-changing requests, including login, need a same-origin `Origin` header, and `X-CSRF-Token` while a session exists. Bearer tokens are ignored here.

**Rights are checked when the request takes effect.** The server authenticates again after a JSON body has arrived, and changes check the caller once more in their transaction. A request that was in flight while its caller was revoked, disabled or demoted fails with `unauthorized`, `device_required` or `forbidden`. This also applies to the external API.

Creating devices, tokens, invites, shares and vault rotations is rate limited per user (`rate_limited` with `Retry-After`).

Access levels: **P** public, **S** session, **D** session on a registered device, **A** administrator on a registered device.

### Types

```ts
Kdf      = { alg: "argon2id", m: number, t: number, p: number, salt: Bytes }
User     = { id, username, role: "admin"|"user", quota_bytes: number /* 0 = unlimited */, used_bytes }
Device   = { id, name, kind: "web"|"cli", public_key, created_at, last_seen_at, last_ip, current: boolean }
NewDevice= { id, name, public_key, envelope }
Session  = { user: User, csrf_token, account_public_key, device: Device|null,
             vault: null | { version, kdf: Kdf, password_envelope, device_envelope, account_private_envelope } }
Content  = { id, encrypted_size, chunk_size, chunk_count, key_envelope, manifest_envelope }
Node     = { id, parent_id: string|null, kind: "file"|"folder", key_envelope, meta_envelope,
             content: Content|null, starred, revision, created_at, updated_at, trashed_at: number|null }
Share    = { id, node_ids, item_count, type: "user"|"link", recipient: {id, username}|null, created_at, expires_at: number|null }
Item     = { node_id, parent_id: string|null, kind, key_envelope, meta_envelope, content: Content|null }
Event    = { id, at, user_id, username, type, ip, detail }
```

`vault` is null unless the session has a registered device or the request itself proved the password (`/auth/login`, `/vault/unlock`). `device_envelope` is empty without a device.

`used_bytes` is exactly what the server compares with `quota_bytes`. It is the sum of:

- the encrypted size of each stored content, counted once even when copies share it, plus 4096 bytes each;
- the announced encrypted size of each unfinished upload, plus 4096 bytes each;
- the envelopes of each file and folder, including trashed ones, plus 1024 bytes each;
- the envelope of each share the user created, plus 1024 bytes each, and the key envelope of each item in it, plus 128 bytes each.

So it is slightly larger than the sum of the file sizes, and it can grow without a new file. Requests that add bytes beyond the quota get `quota_exceeded`; renaming to an envelope of the same size, moving, trashing and deleting always work.

**Limits per user**, independent of the quota: 1,000,000 files and folders, and 1000 unfinished uploads. Beyond them, creating is also `quota_exceeded`, with a message that names the limit. Files and folders can be nested at most 100 levels deep; creating or moving beyond that is `bad_request`.

### Status, authentication, account

| Method and path | Level | Body → result |
|---|---|---|
| GET `/healthz` (no prefix) | P | → `{status:"ok"}` |
| GET `/status` | P | → `{initialized, registration_open, version}` |
| POST `/auth/prelogin` | P | `{username}` → `{kdf}`; unknown users get default parameters and a fake salt: first 16 bytes of HMAC-SHA-256(persisted server secret, ASCII-lowercased username) |
| POST `/auth/register` | P | `{user_id, username, setup_token?, invite?, kdf, auth_key, vault_password_envelope, vault_recovery_envelope, recovery_auth, account_public_key, account_private_envelope, device: NewDevice}` → Session |
| POST `/auth/login` | P | `{username, auth_key, totp_code?}` → Session |
| POST `/auth/logout` | S | → 204 |
| POST `/auth/passkey/begin` | P | → `{challenge_id, options}` |
| POST `/auth/passkey/finish` | P | `{challenge_id, credential}` → Session |
| POST `/auth/recovery/start` | P | `{username, recovery_auth}` → `{recovery_token, user_id, vault_version, vault_recovery_envelope, account_public_key, account_private_envelope}` |
| POST `/auth/recovery/finish` | P | `{recovery_token, vault_version, kdf, auth_key, vault_password_envelope, vault_recovery_envelope, recovery_auth, device: NewDevice}` → Session |
| GET `/session` | S | → Session |
| POST `/account/password` | D | `{current_auth_key, vault_version, kdf, auth_key, vault_password_envelope}` → 204 |
| POST `/account/recovery` | D | `{current_auth_key, vault_version, vault_recovery_envelope, recovery_auth}` → 204 |
| GET `/account/totp` | S | → `{enabled}` |
| POST `/account/totp/enable` | D | `{current_auth_key, secret, code}` → 204; `secret` is 20 bytes, `code` proves that the app was set up; 409 if already on |
| POST `/account/totp/disable` | D | `{current_auth_key}` → 204; 409 if already off |
| GET `/account/sessions` | S | → `{sessions:[{id, created_at, last_seen_at, ip, user_agent, current}]}` |
| DELETE `/account/sessions/{id}` | S | → 204 |
| GET `/account/events` | S | → `{events}` |
| GET `/account/passkeys` | S | → `{passkeys:[{id, name, created_at, last_used_at}]}` |
| POST `/account/passkeys/begin` | D | `{current_auth_key}` → `{challenge_id, options}` |
| POST `/account/passkeys/finish` | D | `{challenge_id, name, credential}` → 201 |
| DELETE `/account/passkeys/{id}` | D | → 204 |

The first user needs the setup token printed in the server log and becomes administrator. Later users need an invite unless `registration_open` is true; this is checked before the username. Usernames match `[a-z0-9._-]{3,32}` after ASCII lowercasing.

Login and recovery for unknown users do the same work as for real ones. Unknown, disabled and wrong-credential cases return the same `unauthorized` error. Inside a session, a wrong `current_auth_key` is 403 `forbidden`, so clients do not mistake it for an expired session.

With two-factor sign-in on, `/auth/login` answers `totp_required` if the password is right but `totp_code` is missing, and `totp_invalid` if the code is wrong or was already used. Wrong codes have their own, stricter rate limit. Repeating a registration never signs in to such an account. `/auth/passkey/finish` needs no code, and `/auth/recovery/finish` turns two-factor sign-in off.

Passkey `options` are the inner `publicKey` object in WebAuthn JSON form, for `parseCreationOptionsFromJSON` and `parseRequestOptionsFromJSON`.

### Devices and vault

| Method and path | Level | Body → result |
|---|---|---|
| GET `/devices` | S | → `{devices}` |
| POST `/devices` | S | `{current_auth_key, vault_version, device: NewDevice}` → Session; sets the device cookie |
| DELETE `/devices/{id}` | D | → 204 |
| POST `/vault/unlock` | S | `{current_auth_key}` → Session with `vault` |
| GET `/vault/keys` | D | → `{version, nodes:[{id, key_envelope}]}` including trashed nodes |
| POST `/vault/rotate` | D | `{current_auth_key, from_version, device_envelope, kdf, auth_key, vault_password_envelope, vault_recovery_envelope, recovery_auth, account_private_envelope, nodes:[{id, key_envelope}]}`, `nodes` last → 204 or 409; removes all other devices with their sessions and API tokens |

A registration replaces the caller's own device if the request carries its cookie. A used ID is always 409, so after a lost answer the client registers a new ID.

`/vault/keys` answers `rate_limited` while the user already has large lists in progress. A transfer that ends early is an error, with or without `Content-Length`, and must not be used.

In `/vault/rotate`, `nodes` must be the last field, otherwise the answer is 400; the order of the other fields is free. The server checks them and the password before it reads the nodes. The body may have 1 MiB plus 512 bytes per node of the user, at most 256 MiB, and one field or node may have about 64 KiB. After the first 30 seconds the average speed must stay above 64 KiB per second, and the transfer may take 30 minutes. More nodes than the user has is 409. `rate_limited` means that the user already has a rotation in progress, that large rotations of others use all memory reserved for them, or that the user rotated too often.

### Nodes

| Method and path | Level | Body → result |
|---|---|---|
| GET `/nodes?parent={id\|root}` | D | → `{nodes}` not trashed |
| GET `/nodes?view=recent\|starred\|trash\|all` | D | → `{nodes}`; `all` feeds client-side search and paths; `trash` lists only trash roots. Lists usually have a `Content-Length`, but not when the server's disk is full; in both cases a transfer that ends early is an error, so retry and never use a partial list. `rate_limited` when the user already receives 2 lists above 1 MiB or the server has no room for more; wait for `Retry-After` and repeat |
| GET `/nodes/{id}` | D | → Node |
| POST `/nodes` | D | `{id, parent_id, vault_version, key_envelope, meta_envelope}` → Node (folder) |
| PATCH `/nodes/{id}` | D | `{revision, meta_envelope?, parent_id?, starred?}` → Node; stale revision or cycle → 409; `parent_id: null` means root, absent means unchanged |
| POST `/nodes/{id}/copy` | D | `{id, parent_id, content_id, vault_version, key_envelope, meta_envelope, content_key_envelope}` → Node; files only, clients recurse folders; 409 if `content_id` is no longer current |
| POST `/nodes/{id}/trash` | D | → Node |
| POST `/nodes/{id}/restore` | D | → Node; goes to root when the parent is gone or trashed |
| DELETE `/nodes/{id}` | D | → 204; permanent, recursive, only when trashed |
| POST `/trash/empty` | D | `{before}` → 204; permanently deletes what was trashed at or before that time; clients send the newest `trashed_at` they showed |
| GET `/nodes/{id}/content/{contentId}/chunks/{index}` | D | → `application/octet-stream` chunk record; `gone` when the server has lost the contents of a file that still exists |

All changes to nodes, and creating and committing uploads, share a limit of 100 per second and user with a burst of 5000; beyond it the answer is `rate_limited`, so wait for `Retry-After` and repeat.

### Uploads

The content ID is the upload ID. Uploads expire after 7 days without activity.

| Method and path | Level | Body → result |
|---|---|---|
| POST `/uploads` | D | `{content_id, node_id, parent_id, chunk_size, chunk_count, encrypted_size}` → Upload; reserves quota; an existing `node_id` means new content for that file |
| GET `/uploads` | D | → `{uploads}` |
| GET `/uploads/{id}` | D | → Upload `{content_id, node_id, parent_id, chunk_size, chunk_count, encrypted_size, received:[index], expires_at}` |
| PUT `/uploads/{id}/chunks/{index}` | D | raw chunk record, `X-Chunk-SHA256` hex → 204; idempotent, atomically replaces a previous record; at most 8 at a time per user, more get `rate_limited`; `not_found` means that the upload cannot continue, so start a new one with a new content ID |
| POST `/uploads/{id}/commit` | D | `{records_root, key_envelope?, vault_version?, meta_envelope, content_key_envelope, manifest_envelope, revision?}` → Node; `key_envelope` and `vault_version` for new nodes, `revision` for existing ones; missing chunks or a different `records_root` → 409 |
| DELETE `/uploads/{id}` | D | → 204 |

`encrypted_size` is the sum of record lengths. The server checks every record length and the total.

### Sharing

| Method and path | Level | Body → result |
|---|---|---|
| GET `/users/lookup?username=` | D | → `{id, username, public_key}`; rate limited |
| GET `/shares` | D | → `{shares, link_policy:{enabled, max_ttl_days}}` created by the user; `max_ttl_days` 0 means no limit |
| POST `/shares` | D | `{id, type, recipient_id?, envelope, items:[{node_id, key_envelope}], expires_at?}` → Share; 1 to 2000 items |
| DELETE `/shares/{id}` | D | → 204; owner revokes, or recipient removes |
| GET `/shares/incoming` | D | → `{shares:[{id, owner:{id, username, public_key}, envelope, items, file_count, created_at, expires_at}]}`; `items` holds only the top level |
| GET `/shares/{id}` | D | → one incoming share with all its items |
| GET `/shares/{id}/nodes/{nodeId}/chunks/{index}?content={contentId}` | D | → chunk record for the recipient |
| GET `/public/shares/{id}` | P | → `{id, envelope, items, expires_at}`; expired, revoked or unknown → 410 |
| GET `/public/shares/{id}/nodes/{nodeId}/chunks/{index}?content={contentId}` | P | → chunk record |

Chunk requests answer `gone` when the server has lost the contents, like those of nodes. `node_ids` of a share, and items with a null `parent_id`, are those whose folder is not part of the share. Trashed items are not served, and a share ends when its last item is deleted. Disabling public links takes effect immediately. Requests to `/public/shares` share a limit of 20 per second and IP address (IPv6: /64) with a burst of 600; beyond it, or while too many lists of public shares are being read, the answer is `rate_limited`.

### API tokens

| Method and path | Level | Body → result |
|---|---|---|
| GET `/tokens` | D | → `{external_api_enabled, tokens:[Token]}` own tokens |
| POST `/tokens` | D | `{name, scopes:[], expires_at?}` → `{token: Token, secret}`; the secret is shown once |
| DELETE `/tokens/{id}` | D | → 204 |

`Token = {id, name, scopes, created_at, expires_at, last_used_at, device_id, user:{id, username}}`

### Administration

| Method and path | Level | Body → result |
|---|---|---|
| GET `/admin/status` | A | → `{version, go_version, uptime_seconds, schema_version, users, nodes, stored_bytes, disk_free_bytes, disk_total_bytes, tls_not_after}` |
| GET `/admin/users` | A | → `{users:[User & {disabled, created_at, last_login_at}]}` |
| PATCH `/admin/users/{id}` | A | `{disabled?, quota_bytes?, role?}` → user; the last enabled admin cannot be demoted or disabled |
| GET, POST `/admin/invites`, DELETE `/admin/invites/{id}` | A | POST `{expires_at?}` → `{id, code, expires_at}`; code shown once |
| GET, PATCH `/admin/settings` | A | Settings |
| GET `/admin/tokens`, DELETE `/admin/tokens/{id}` | A | all tokens |
| GET `/admin/api-usage` | A | → `{days:[{day, requests, denied}], recent:[{at, token_id, username, method, route, status, ip}]}` |
| GET `/admin/events?before=` | A | → `{events}` |
| GET, POST `/admin/backups` | A | → `{backups:[{name, size, created_at}]}` database backups |

`Settings = {external_api_enabled: false, registration_open: false, public_links_enabled: true, max_link_ttl_days: 0, default_quota_bytes: 0, max_file_bytes: 0, backup_interval_hours: 24, backup_keep: 7}`; values shown are defaults, 0 means unlimited or off.

GET `/admin/invites` returns `{invites:[{id, created_by, created_at, expires_at, used_by}]}` with usernames. Event IDs are numbers, and `before` is an event ID. Setting maximums: 3650 link days, 8760 backup hours, 1000 kept backups, 2^53-1 bytes. Disabling a user deletes their sessions. Tokens can be created while the external API is disabled; they do not work until it is enabled.

No endpoint returns another user's envelopes to an administrator.

## 2. External API: `/api/v1/external`

Disabled by default. A single middleware reads `external_api_enabled` on **every** request, before looking at credentials, and answers `external_api_disabled`. Cookies are ignored.

`Authorization: Bearer pvl_{tokenId}_{base64url(32 random bytes)}`. Split on the first two underscores only, because base64url contains `_`. The server stores SHA-256 of the secret part and compares in constant time. Deleting a token deletes its bound device. A token never exceeds its owner's rights; disabled users' tokens fail.

| Path (same shapes as internal) | Requirement |
|---|---|
| GET `/me` → `{user, account_public_key, kdf, scopes, device: Device\|null, vault: null \| {version, device_envelope, account_private_envelope}}` | valid token |
| POST `/vault/unlock` `{current_auth_key}` → `{version, password_envelope, account_private_envelope}` | valid token |
| POST `/devices` `{current_auth_key, vault_version, device: NewDevice}` → Device (`cli`), bound to the token | valid token without a device |
| GET `/nodes`, `/nodes/{id}`, content chunks | `files:read` |
| `/uploads` (all methods) | `files:write` |
| PATCH `/nodes/{id}`, POST `/nodes/{id}/copy` | `files:write` for files, `folders:write` for folders |
| POST `/nodes` | `folders:write` |
| POST `/nodes/{id}/trash`, `/restore`, DELETE `/nodes/{id}` | `files:delete` |
| GET `/shares`, `/shares/incoming`, `/shares/{id}`, `/shares/{id}/nodes/{nodeId}/chunks/{index}` | `shares:read` |
| POST, DELETE `/shares`, GET `/users/lookup` | `shares:write` |

Everything except these three also requires a bound device (`device_required`). `vault` is null without one. Repeating POST `/devices` with identical fields returns the bound device; a second device on one token or a used device ID is 409. A two-factor code is not asked for, because only a signed-in user can create the token.
