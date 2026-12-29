# External API

For automation, Pavilion has an HTTP API at `/api/v1/external`. The exact contract, with every endpoint, type and error, is in [protocol/api](../../protocol/api/README.md). `/api/v1` without `external` is for the web application only and may change with it.

## Access

1. An administrator enables the external API. It is off by default, and turning it off blocks all tokens immediately.
2. A user creates a token with only the scopes it needs, and an expiry date. The secret is shown once.
3. The client asks the user for the account password once, opens the vault key with it and registers its own device key.

Without step 3 a token can only call `/me`, `/vault/unlock` and `/devices`.

| Scope | Allows |
|---|---|
| `files:read` | list items and download encrypted chunks |
| `files:write` | upload, change and copy files |
| `folders:write` | create and change folders |
| `files:delete` | trash, restore and permanently delete |
| `shares:read`, `shares:write` | see shares; create and revoke them |

## Example

```sh
curl --fail-with-body -H "Authorization: Bearer $TOKEN" https://files.example.com/api/v1/external/me
```

Read the token from a file or a secret store so that it does not end up in the shell history.

Everything is end-to-end encrypted: names and contents arrive as ciphertext, and uploads must be encrypted by the client. Use the official CLI (`pavilion`), or implement the [encryption protocol](../../protocol/encryption/README.md) and check it against the [test vectors](../../protocol/file-format/README.md).

## Rules for clients

- Verify the TLS certificate.
- Wait for the time in `Retry-After` after a 429.
- Repeating a create or commit with the same IDs and data is safe after a network error.
- A 409 means the item changed: read it again before retrying.
- Within v1, new fields and endpoints may be added to responses, so ignore unknown fields. The server rejects unknown fields in requests.
