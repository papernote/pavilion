# Protocol test vectors

`vectors.json` holds deterministic test vectors for [the encryption protocol v1](../encryption/README.md). All secrets in it are fake. The Go package `cli/internal/crypto` generates it, and both the Go and TypeScript tests consume it.

```
go test ./cli/internal/crypto                                      # verify the committed file
go test ./cli/internal/crypto -run TestVectorsAreCurrent -update   # regenerate it
```

## Conventions

- Binary values are base64url without padding. IDs are 32 lowercase hex characters. Numbers are JSON integers below 2^53.
- An optional field that does not apply is absent, never `null`.
- `error` is present only in negative cases. In lists that mix both, an entry without `error` must succeed.
- Fixed nonces are inputs for test code only. Production code must not accept a nonce.

| `error` | Meaning |
|---|---|
| `unsupported_version` | unknown envelope, manifest or metadata version; must be distinguishable from every other error |
| `unsupported_algorithm` | unknown or unexpected algorithm byte |
| `malformed` | wrong length, structure or field value |
| `decrypt` | authentication failed |
| `manifest_mismatch` | the manifest differs from the API's chunk size or count |
| `missing_chunk` | fewer records than the manifest requires |
| `root_mismatch` | every chunk opened, but the records root differs |

Every negative case must be rejected. Only `unsupported_version` must be matched exactly; the other names describe where the Go implementation rejects, and another implementation may classify them differently.

## Top level

`format` is `"pavilion-vectors"` and `version` is `1`. All other members are arrays.

### `passwords`

`name`, `password` (not normalized), `salt`, `m` (KiB), `t`, `p`, `master` (32 bytes).

### `password_params`

`name`, `salt_size` (bytes), `m`, `t`, `p`, `valid`. Entries with `valid: false` must be refused before any derivation. The salt value is irrelevant.

### `recovery_keys`, `recovery_keys_invalid`

Valid: `name`, `input` (text to parse), `key` (20 bytes), `display` (canonical text). Invalid: `name`, `input`.

### `derived_keys`

`name`, `input` (HKDF input), `info`, `output` (32 bytes). `name` is one of `auth`, `password_wrap`, `recovery_auth`, `recovery_wrap`, `node_wrap`, `account_wrap`, `link_wrap`.

### `private_keys`

`name`, `pkcs8` (DER), `valid`, and for valid keys `public_key` (65 bytes). Invalid keys lack the embedded public key, embed a wrong one, or are truncated. Web Crypto in Node.js imports a key without the embedded public key, so that case needs an explicit check.

### `envelopes` (symmetric)

| Field | Content |
|---|---|
| `name` | test name |
| `key` | 32-byte AES key |
| `context_args` | input of the context builder, see below |
| `context` | expected context string, also in negative cases |
| `nonce`, `plaintext` | present in valid cases |
| `envelope` | complete envelope |
| `error` | negative cases |

`context_args.kind` selects the builder. The other members are its arguments:

| `kind` | Members |
|---|---|
| `vault-key/password`, `vault-key/recovery` | `user_id`, `vault_version` |
| `account-key` | `user_id` |
| `node-key` | `user_id`, `node_id` |
| `node-meta` | `node_id` |
| `content-key` | `node_id`, `content_id` |
| `link` | `share_id` |
| `share-item` | `share_id`, `node_id` |
| `device` (HPKE) | `user_id`, `device_id`, `vault_version` |
| `share` (HPKE) | `share_id`, `owner_id`, `recipient_id` |

### `hpke`

`name`, `recipient_private_pkcs8`, `recipient_public`, `sender_public`, `context_args`, `context`, `envelope`, and `plaintext` or `error`. Valid cases also have `sender_private_pkcs8`. These envelopes are only to be **opened**: sealing uses a random ephemeral key.

### `metadata`

`name`, `plaintext` (padded bytes), and either `error` or:

- `fields`: the decoded `name`, `mime`, `size`, `modified`, `description`. Absent fields are absent.
- `unknown` (optional): members that must be ignored by the reader and survive a rewrite with the same JSON value.

The order of JSON members is not normative, so compare rewritten metadata after parsing it.

### `disk_names`

`input`, `safe`. Names the CLI may or may not use as a file name.

### `codes`

`kind` (always `account`), `user_id`, `account_public_key`, `code`.

### `contents`

| Field | Content |
|---|---|
| `name` | unique, referenced by `contents_invalid` |
| `content_id`, `content_key` | |
| `chunk_size`, `chunk_count`, `plaintext_size` | |
| `plaintext_sha256` | SHA-256 of the whole plaintext |
| `records` | one entry per chunk, in order |
| `root` | records root |
| `manifest_nonce`, `manifest_aad`, `manifest_plaintext`, `manifest` | manifest inputs and the complete envelope |

The plaintext is not embedded. Byte `i` (from 0) is:

```
(i * 31 + floor(i / 256) * 17 + 7) mod 256
```

Bytes 0, 1, 255 and 256 are 7, 38, 232 and 24.

Each record has `index`, `nonce`, `aad` (29 bytes), `size` (whole record), `sha256` (of the whole record) and, up to 2048 bytes, the full `record`. Rebuild larger records in test code: `nonce || AES-256-GCM(content_key, nonce, aad, chunk)`. Check them against `sha256`, then open them with the production code.

### `contents_invalid`

`name`, `content` (name of the entry in `contents`), `order`, optional `change`, `error`. Use the unchanged manifest of `content`. Build the list of records to serve:

1. Take the original records at the indices in `order`. Position `n` in this list is served as chunk `n`. A request past the end finds no record.
2. If `change` is present, alter the record at `change.position`:
   - `op: "flip"`: XOR the byte at `offset` with 1.
   - `op: "truncate"`: keep the first `size` bytes.
   - `op: "reencrypt"`: encrypt the same chunk again with `nonce` and the original AAD.

A reader requests exactly `chunk_count` records, so extra records are never read.

### `manifests_invalid`

`name`, `content_id`, `content_key`, `api_chunk_size`, `api_chunk_count` (values as reported by the API), `envelope`, `error`.

## Random cross-checks

Each implementation also writes a file of fresh random output, produced only by its production code, which the other one opens. It is a temporary file and must not be committed. Paths must be absolute, because Go runs tests in the package directory.

```
go test ./cli/internal/crypto -run TestInteropWrite -count=1 -interop-out=/abs/go.json
go test ./cli/internal/crypto -run TestInteropOpen  -count=1 -interop-in=/abs/ts.json
```

Without the flags both tests are skipped. The file has these members:

| Member | Content |
|---|---|
| `format` | `"pavilion-interop"` |
| `version` | `1` |
| `producer` | `"go"` or `"typescript"` |
| `passwords` | as in `vectors.json` |
| `envelopes` | as in `vectors.json`: `name`, `key`, `context_args`, `context`, `plaintext`, `envelope` |
| `hpke` | as in `vectors.json`, `sender_private_pkcs8` optional |
| `metadata` | `name`, `node_id`, `node_key`, `envelope`, `fields` |
| `contents` | `name`, `content_id`, `content_key`, `chunk_size`, `chunk_count`, `plaintext_size`, `manifest`, `records` |

In this file `contents[].records` is an array of complete records as base64url strings, and the plaintext follows the byte rule above. Every entry must open. All five lists must be present and not empty. `envelopes` should cover every symmetric `kind`, `hpke` both HPKE kinds, and `contents` the sizes 0, 1, 65536 and 131073 with `chunk_size` 65536.
