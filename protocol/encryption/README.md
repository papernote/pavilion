# Pavilion Encryption Protocol v1

Status: **draft, pending independent human review**. Normative for browser and CLI. Any change is a security-sensitive breaking change.

## 1. Conventions

- Primitives: AES-256-GCM (96-bit nonce, 128-bit tag), HKDF-SHA-256, Argon2id v0x13, SHA-256, HPKE (RFC 9180).
- Integers are unsigned big-endian. `||` is byte concatenation.
- IDs (user, device, node, content, share) are 16 random bytes, written as 32 lowercase hex characters. The client generates them.
- Bytes inside JSON are base64url without padding; non-zero trailing bits are rejected.
- Every nonce is 12 fresh bytes from the platform CSPRNG. A nonce is never derived, stored for reuse, or chosen by the server.
- `HKDF(ikm, info)` has an empty salt and 32 bytes of output unless stated otherwise.
- Context strings are UTF-8. Their variable fields are hex IDs or decimal integers, so `|` is unambiguous.
- P-256 public keys are 65-byte uncompressed SEC1 points. Private keys are PKCS#8 DER including the public key; one without it is rejected.
- `code(x)` is uppercase RFC 4648 base32 of SHA-256(x), first 32 characters, in groups of 4 joined by `-`.

## 2. Key hierarchy

```
password --Argon2id--> master --HKDF--> auth key      (sent to server, which stores Argon2id of it)
                              --HKDF--> password wrap key --seals--> vault key
recovery key ----------HKDF--> recovery auth          (sent to server, which stores SHA-256 of it)
                       --HKDF--> recovery wrap key --seals--> vault key
device key pair (P-256) --HPKE Auth--> vault key
vault key --HKDF--> node wrap key    --seals--> node key (random, one per file or folder)
          --HKDF--> account wrap key --seals--> account private key (P-256)
node key --seals--> metadata
         --seals--> content key (random, one per uploaded content) --> chunks, manifest
account key pair --HPKE Auth--> share key (sharing with a user)
link secret (URL fragment) --HKDF--> link wrap key --seals--> share key
share key --seals--> node key of each shared item
```

| Derived key | HKDF input | `info` |
|---|---|---|
| Auth key | master | `pavilion/v1/auth` |
| Password wrap key | master | `pavilion/v1/password-wrap` |
| Recovery auth | recovery key | `pavilion/v1/recovery-auth` |
| Recovery wrap key | recovery key | `pavilion/v1/recovery-wrap` |
| Node wrap key | vault key | `pavilion/v1/node-wrap` |
| Account wrap key | vault key | `pavilion/v1/account-wrap` |
| Link wrap key | link secret | `pavilion/v1/link-wrap` |

The vault, node, content keys and the link secret are 32 random bytes each.

### Password derivation

`master = Argon2id(NFKC(password) as UTF-8, salt = 16 random bytes, m = 65536 KiB, t = 3, p = 1, 32 bytes)`.

The password is not trimmed, and unpaired surrogates are rejected. Clients refuse server-supplied parameters below m = 65536, t = 3, p = 1, or above m = 262144, t = 10, p = 4, or a salt that is not 16 bytes. This stops a server from requesting a cheap derivation.

The password envelope lets a new device open the vault with the password alone. Its cost: whoever obtains the database can guess weak passwords offline. Clients require at least 12 Unicode code points, counted before NFKC, and warn when a password contains characters outside ASCII, because Unicode versions may normalize newly assigned characters differently.

### Recovery key

20 random bytes, shown as RFC 4648 base32 in 8 groups of 4 joined by `-`. Parsing uppercases ASCII letters and removes ASCII whitespace and `-`.

## 3. Symmetric envelope

```
0      1      2           14
| 0x01 | 0x01 | nonce(12) | ciphertext || tag(16) |
  ver    alg
```

AAD is the UTF-8 context. Unknown versions or algorithms are rejected before decryption, each with its own error.

| Sealed value | Key | Context |
|---|---|---|
| Vault key | password wrap | `pavilion/v1/vault-key/password\|{userId}\|{vaultVersion}` |
| Vault key | recovery wrap | `pavilion/v1/vault-key/recovery\|{userId}\|{vaultVersion}` |
| Account private key | account wrap | `pavilion/v1/account-key\|{userId}` |
| Node key | node wrap | `pavilion/v1/node-key\|{userId}\|{nodeId}` |
| Metadata | node key | `pavilion/v1/node-meta\|{nodeId}` |
| Content key | node key | `pavilion/v1/content-key\|{nodeId}\|{contentId}` |
| Share key (link) | link wrap | `pavilion/v1/link\|{shareId}` |
| Node key in a share | share key | `pavilion/v1/share-item\|{shareId}\|{nodeId}` |
| Plaintext hash of an uploaded chunk, browser only | node key | `pavilion/v1/local-chunk\|{contentId}\|{index}` |

`vaultVersion` starts at 1 and increases by 1 at each vault key rotation.

### Metadata plaintext

UTF-8 JSON, right-padded with spaces (0x20) to the next multiple of 256 bytes (none added at an exact multiple) to blur name lengths. Invalid UTF-8 is rejected, field names are case-sensitive, and unknown fields are ignored but preserved when rewriting. A leading BOM is rejected. When reading, lone surrogate escapes become U+FFFD so the item stays manageable; writers reject them. Readers do not require the padding or the optional fields, but reject known fields that are `null` or of the wrong type, and a negative `size`. `modified` may be negative for dates before 1970.

```json
{"v":1,"name":"report.pdf","mime":"application/pdf","size":12345,"modified":1767000000000,"description":""}
```

Folders use only `v`, `name` and optionally `description`. Names are 1 to 255 Unicode code points. Clients treat decrypted metadata as untrusted:

- The CLI refuses names that are `.` or `..`, or contain `/`, `\` or NUL, when writing to disk.
- `mime` never decides what is executed. Clients preview only an allowlist of passive types and never render HTML, SVG or XML as a document. Everything else is saved as `application/octet-stream`.

## 4. HPKE envelope

RFC 9180 **Auth mode**, single-shot, with DHKEM(P-256, HKDF-SHA256) `0x0010`, HKDF-SHA256 `0x0001`, AES-256-GCM `0x0002`.

```
| 0x01 | 0x02 | enc(65) | ciphertext(32) || tag(16) |
```

`info` and `aad` are both the context. The sender key is always the sender's **account key pair**. `@hpke/core` must be given a full `CryptoKeyPair`, because it cannot derive the public key from a non-extractable private key.

| Sealed value | Recipient key | Context |
|---|---|---|
| Vault key | device | `pavilion/v1/device\|{userId}\|{deviceId}\|{vaultVersion}` |
| Share key | recipient account | `pavilion/v1/share\|{shareId}\|{ownerId}\|{recipientId}` |

## 5. Chunked content format

- Plaintext is split into chunks of `chunkSize`: a power of two from 65536 to 16777216. Default 4194304. Only the last chunk may be shorter, and it is never empty.
- An empty file has zero chunks. At most 1048576 chunks per content.

Chunk record, encrypted with the content key: `nonce(12) || ciphertext || tag(16)`.

Chunk AAD (29 bytes): `"PVC1" || version(1)=0x01 || contentId(16) || index(4) || chunkSize(4)`.

The manifest is a symmetric envelope (section 3 framing) under the content key.

Manifest AAD (21 bytes): `"PVM1" || version(1)=0x01 || contentId(16)`.

Manifest plaintext (56 bytes):

```
0        4        5        6            8             12             16                24
| "PVM1" | ver=1  | alg=1  | reserved=0 | chunkSize(4)| chunkCount(4)| plaintextSize(8)| root(32) |
```

`root = SHA-256(SHA-256(record_0) || ... || SHA-256(record_n-1))`; for zero chunks, `SHA-256("")`.

### Encrypting

Every upload uses a new content ID and content key. An encrypted record is kept until the server acknowledges it, and retries send the same bytes. If the record is lost (page reload), the chunk is encrypted again with a **fresh random nonce**. The writer keeps the SHA-256 of the last acknowledged record for each index in its own local state and never takes these hashes from the server.

Before the first chunk the writer persists content ID, content key, node key (node key sealed under the node wrap key, content key under the node key, as in section 3), chunk size, and source size and modification time, plus the file identity (inode and change time) where the platform offers it. If any of these is missing or the source changed, it abandons the upload and starts with a new content ID. Browsers have no such identity, so they also store the SHA-256 of each uploaded chunk's plaintext, sealed as in section 3 and never sent to the server, and start over when the file no longer matches. An index without a locally stored hash is uploaded again, even if the server lists it as received. Only one tab or process may drive an upload at a time.

Commit sends `root` as `records_root`; the server compares it with the records it holds, so a replaced record is caught before the file is registered.

### Decrypting

1. Open the manifest. Check magic, versions, reserved, chunk size limits, and `chunkCount == ceil(plaintextSize / chunkSize)`. The manifest is authoritative: reject if the API's `chunk_size` or `chunk_count` differ.
2. For each index in order, check the record length, hash it, then open it.
3. Compare `root`. The output is not complete until this passes.

A streaming reader writes to a temporary location and publishes it only after step 3. This detects missing, reordered, duplicated, replaced and truncated chunks. A partial preview may show verified chunks but must not be offered as a saved file.

## 6. Devices

A device adds itself with the password; no other device takes part.

1. The client proves the auth key to the server and receives the password envelope and the account private key envelope. A session that has neither a registered device nor just proved the password, for example after a passkey sign-in on a new browser, receives **no** envelope.
2. It opens the vault key with the password wrap key. Only someone who knows the password could have sealed that envelope, so it authenticates the vault key.
3. It opens the account private key envelope with the vault key and derives the public key from it. The 65 bytes must equal the account public key that the server announced, and the pinned one if there is one. Then the client pins the key. A later change of the pinned key is an error, not a prompt.
4. It creates a P-256 key pair and seals the vault key to it. In browsers the private key is non-extractable and stored in IndexedDB.
5. It registers public key and envelope, again with the auth key. The server sets a random device credential (HttpOnly cookie, or bound API token for the CLI) and stores its hash. From then on the device opens its own envelope, without the password.

If any step before 5 fails, the client pins and registers nothing. If the device envelope cannot be opened later, the client asks for the password and registers again.

A browser stores the username and user ID together with the pinned key and refuses any other pairing. Only registration and account recovery may assign a known username to a new user ID. A pinned account without a stored username, for example after a lost registration answer, gets one only when the password opens its envelope, or through registration or recovery.

A passkey stores the 16 raw bytes of the user ID as its user handle. The browser refuses to create a passkey for another user ID, and refuses a session whose user ID differs from the returned handle. If the authenticator returns no handle and the browser does not know the account, there is nothing to compare with. A passkey signs in but opens nothing: a new browser still needs the password.

Removal deletes the device envelope, credential, sessions and bound tokens. It cannot erase a vault key the device already holds; users should then rotate the vault key.

### Two-factor sign-in

Optional, off by default. It is TOTP (RFC 6238: SHA-1, 6 digits, 30 seconds, 20-byte secret created by the client). The server accepts one step before and after the current one, and each code once. While it is on, every sign-in with the password needs a code. Passkeys need none, because they already prove possession and user verification. The CLI needs none, because its API token comes from a signed-in user. Account recovery turns it off, so the recovery key is the way back after losing the authenticator.

It is an access control of the server, **not** part of the encryption: the server must store the secret in a usable form, and whoever holds the database and the password can open the vault without a code.

## 7. Password change and recovery

- **Password change:** new salt, new master, the same vault key sealed again. No file is re-encrypted. All other sessions are revoked; devices stay.
- **Recovery:** send username and recovery auth; receive the recovery envelope and a single-use token valid for 10 minutes; open the vault key; set a new password, a **new recovery key**, and a new device. All previous sessions, devices, passkeys and API tokens are revoked, and two-factor sign-in is turned off.
- **Activating a recovery key** (registration, recovery, rotation, replacement): before sending the request, the client stores the device key pair locally, shows the new recovery key, and requires confirmation that it was saved. After an unknown outcome the user keeps both keys until one is shown to work; a later failed check does not make the outcome known. Replacing only the recovery key does not protect the vault from someone who saw the old one and has an old envelope; that needs a vault key rotation.
- Nobody, including the administrator, can restore access without the password or the recovery key. A signed-in device keeps working without them, but cannot set new ones.

## 8. Vault key rotation

A trusted device generates a new vault key and `vaultVersion + 1`, then re-seals every node key, the account private key, the password envelope (asking for the password), a new recovery envelope (new recovery key), and an envelope for **itself only**. All other devices are removed with their sessions and bound API tokens, and must be added again; device keys listed by the server are never trusted here. The server applies all of it in one transaction and rejects it if the version or the set of nodes (trashed ones included) has changed.

Every request that stores something sealed under the vault key, or a sealed vault key, carries `vault_version`. The server rejects a stale version, so a client that missed a rotation cannot write data nobody can open.

Rotation protects **new** files. New content for an existing file is still sealed under its old node key, so only uploading it as a new file excludes a former key holder.

The account key pair is not rotated in v1. A removed device still knows it and, together with the server, can open new shares sent to the user and forge device envelopes.

## 9. Sharing

- **Share:** 1 to 2000 files and folders of one owner, read-only. The client generates a random 32-byte share key for each share and seals the node key of every item under it. A folder does not include its contents by itself: each file and folder inside is an item of its own, so items added later are not shared.
- **User share:** the share key in an HPKE envelope from owner to recipient. Public keys come from the server, so clients show an account fingerprint, `code("pavilion/v1/account-fingerprint" || userId(16) || accountPublicKey)`, for comparison over another channel. Without that comparison a malicious server can substitute keys.
- **Public link:** `https://host/s/{shareId}#{base64url(linkSecret)}`. Browsers do not send the fragment. The page reads it, removes it from the address bar, and sends no referrer. The secret opens the share key. Anyone with the whole link can read all items.
- **Revocation** stops the server from serving ciphertext. It cannot erase plaintext or keys already obtained. Later versions of the same file use the same node key; upload as a new file to exclude former recipients.
- **Read-only is enforced by the server.** A key holder colluding with the server can forge content and metadata. Recipients can read the description. The server reports which shared folder an item is in, so it can rearrange items within a share, but not rename or replace them unnoticed.
- Write access is not part of v1.

## 10. What the server can see and do

Visible: username, public keys, IDs, folder tree shape, node kind, encrypted sizes, chunk counts, timestamps, starred and trashed flags, who shares with whom, IP addresses, user agents, device names, and activity.

Not visible: passwords, vault/node/content keys, file contents, file and folder names, MIME types, descriptions, exact modification dates.

A malicious server can also: withhold or delete data, move nodes in the tree, serve an **older valid version** of metadata, content or a vault state, and replace the web application's JavaScript. v1 does not detect rollback. See `docs/security/threat-model.md`.

## 11. Versioning

Contexts, envelopes, chunks and manifests each carry a version. Readers reject unknown versions with a distinct "unsupported version" error and never fall back. Writers use the newest version. Old readers stay in the code base for as long as such data may exist.

## 12. Interoperability tests

`protocol/file-format/vectors.json` holds deterministic vectors with fixed keys and nonces, used by both Go and TypeScript tests. It contains valid cases for every derivation, envelope and context, chunked files of 0 bytes, 1 byte, exactly one chunk and several chunks, the account fingerprint, and HPKE envelopes to **open**. Negative cases: wrong key, wrong context, flipped tag, truncated envelope, unknown version, and missing, reordered, duplicated or truncated chunks.

Each side also writes fresh random output that the other side opens. Injecting nonces is possible only in test code.
