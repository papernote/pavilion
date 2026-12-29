# Architecture

Pavilion is a modular monolith: one Go server binary with the compiled React application embedded, one SQLite database, and a directory of encrypted objects. The CLI is a separate binary.

```
browser (React, Web Crypto) --HTTPS /api/v1-----------> server --> SQLite (metadata, envelopes)
CLI (Go crypto) -------------HTTPS /api/v1/external---->        --> filesystem (encrypted chunks)
```

## Repository rules

- One Go module, `pavilion`, at the repository root. `server/internal` and `cli/internal` cannot import each other. Shared behaviour is defined by `protocol/` and its test vectors.
- Build outputs: `bin/pavilion-server` from `server/cmd/pavilion`, `bin/pavilion` (CLI) from `cli/cmd/pavilion`. The names differ because both can be on one PATH.
- HTTP handlers live in `server/internal/api` and only decode, authorize through middleware, call a domain service, and encode. Domain packages hold logic and SQL.
- React components in `web/src/components` are presentational. Logic lives in `features`, `services`, `stores` and `hooks`.

## Server packages

| Package | Responsibility |
|---|---|
| `config` | file, environment and flag configuration |
| `certs` | TLS certificate reload and self-signed trial certificates |
| `logging` | structured log with size-based rotation |
| `fsutil` | small file system helpers |
| `identity` | the caller of a request, its scopes, and the recheck inside transactions |
| `database` | connection, WAL, migrations, pre-migration backup, scheduled backup |
| `instance` | pairing of database and object store, process lock, consistency check |
| `storage` | atomic chunk files, addressed only by validated IDs |
| `auth` | registration, login, two-factor codes, sessions, passkeys, recovery, rate limiting |
| `users`, `devices` | accounts, quotas, devices, vault rotation |
| `encryption` | structural validation of envelopes; it has no keys and never decrypts |
| `folders`, `files`, `uploads`, `sharing` | domain operations |
| `admin` | settings, invites, tokens, events, API usage |
| `api` | routing, middleware, internal and external handlers |
| `web` | embedded frontend, SPA fallback, security headers |

## Dependencies

| Dependency | Reason |
|---|---|
| `modernc.org/sqlite` | SQLite without cgo, so the binary stays static |
| `golang.org/x/crypto` | Argon2id |
| `golang.org/x/text` | NFKC in the CLI |
| `golang.org/x/term`, `golang.org/x/sys` | hidden prompts and Windows file locks in the CLI |
| `github.com/go-webauthn/webauthn` | WebAuthn verification |
| `github.com/cloudflare/circl` | HPKE Auth mode in the CLI |
| `@hpke/core` | HPKE Auth mode over Web Crypto |
| `hash-wasm` | Argon2id in the browser (needs `wasm-unsafe-eval` in the CSP) |
| `pdfjs-dist` | PDF rendering without a plugin |
| `qrcode.react` | QR code for authenticator apps, drawn in the browser so that the secret goes nowhere else |
| React, React Router, MUI, Emotion, Vite, Vitest | selected stack |

## Configuration

Order: defaults, JSON file (`--config`), `PAVILION_*` environment variables. Paths are independent of each other.

| Key | Default |
|---|---|
| `listen` | `127.0.0.1:8443` |
| `public_url` | `https://localhost:8443` (host validation, origin check, WebAuthn) |
| `tls_cert`, `tls_key` | required, unless `insecure_http` is set on a loopback address |
| `http_redirect_listen` | empty (off) |
| `database_path` | `./data/db/pavilion.db` |
| `storage_path` | `./data/objects` |
| `uploads_path` | `./data/uploads` |
| `backup_path` | `./data/backups` |
| `log_path` | `./data/logs/pavilion.log` |

`pavilion-server` subcommands: `serve` (default), `cert` (self-signed certificate for testing), `backup`, `restore`, `check` (compare database and objects), `pair` (join a database and an object store on purpose), `health` (probe for Docker), `version`.

## Object storage

Uploads are written to `uploads/{contentId}/{index}` through a temporary file, fsync and rename. Commit moves the directory to `objects/{aa}/{bb}/{contentId}`, then registers it in one database transaction. Commit is serialized with chunk writes per content ID; one content never waits for another, and no lock on files is taken inside a database transaction. If a crash left the directory already moved, a repeated commit skips the move. Every chunk file's presence and size is checked before the transaction. If the transaction refuses the commit, a directory that this commit moved is moved back.

Contents are immutable. **No background job deletes an object because the database does not know it**, since the database may be older than the objects:

- When a user's request releases the last reference to a content, the same transaction adds its ID and the modification time of its object directory to `released_contents`. After the transaction the directory is renamed to `objects/.tmp/deleted-{contentId}` and deleted there, then the row is removed. A job finishes interrupted deletions every 15 minutes. Under the lock of the content it first checks the rest of the database: if a `contents`, `uploads` or `nodes` row uses the ID, the row is dropped and the object kept. If the directory has another modification time, it is not the object that was deleted: it is kept, the row stays, and the log says so once per server run.
- Expired and cancelled uploads lose only their row and their directory in `uploads`. An object that a crashed commit already moved stays, unreferenced. A chunk sent for such an upload is accepted only if it equals the stored one, otherwise the answer is `not_found` and the client starts a new upload.
- Upload directories without a row and temporary files in `uploads` are removed after 24 hours, temporary files also at start.
- Only the offline command `check --delete-unreferenced` deletes unreferenced objects.

A chunk whose file is missing answers `gone` and is logged once per content and server run.

## Instance ID and locks

Migration 1 stores a random `instance_id` in `settings`; `storage_path/.pavilion-instance` holds the same ID. Before the server opens the database for writing, it compares both:

| Database | `storage_path` | Result |
|---|---|---|
| none or empty | no marker, no objects | new installation |
| none or empty | marker or objects | refused |
| ID | same ID | starts |
| ID | another ID | refused |
| either ID missing | | starts and writes the missing ID if at least one listed content is stored, or if both sides are empty; otherwise refused |

`pair` overrides this. If the marker disappears while the server runs, for example because the disk was unmounted, commits and reads of missing chunks fail with `internal` instead of `gone`.

`serve` and `pair` hold an exclusive lock on `DATABASE_PATH.lock`, `storage_path/.pavilion-lock` and `uploads_path/.pavilion-lock`; `restore` locks only the first. The operating system releases the locks when the process ends, even after a crash. The empty files stay.

## Quota counters

`users.used_bytes` and `users.node_count` are maintained by triggers in migration 1, so the quota check does not scan the user's files. The overhead constants exist in the triggers and in `files`; a test and `pavilion-server check` compare the counters with a full recount.

## Lists and slow clients

Node and vault key lists are read completely before the first byte is sent, so a slow client holds no database snapshot and cannot stop WAL checkpoints. Up to 1 MiB stays in memory; longer lists go to a temporary file in `uploads_path/.tmp`. All these files share a budget of 2 GiB or 10% of the free space, whichever is smaller, and one user gets at most half of it and 2 files; beyond that the answer is `rate_limited`. Short lists need no file, so they still work. Reading has its own limits: a pool of 8 connections, 2 lists at a time per user, and 2 minutes per list.

If a list does not fit into the budget at all, or the file cannot be written, it is sent directly while it is read, so that files can still be listed and deleted on a full disk. This holds a snapshot, so it must finish within a minute, and only 1 per user and 4 in total run at the same time. After a checkpoint the WAL file is cut to 64 MiB.

Changes to nodes, and creating and committing uploads, share a limit of 100 per second and user with a burst of 5000. Chunks do not count.

## Automatic backups

Only readable backups with the instance ID of the running database count as the last backup or are removed as old ones. Backups dated in the future are neither counted nor removed, and nothing is removed while the database has no users.
