# Configuration

Values are taken from defaults, then the JSON file given with `--config`, then environment variables. The variable for a key is `PAVILION_` plus the key in capitals, such as `PAVILION_PUBLIC_URL`. Unknown keys in the file are an error; unknown `PAVILION_*` variables only cause a warning. Changes need a restart.

| Key | Default | Meaning |
|---|---|---|
| `listen` | `127.0.0.1:8443` | address and port of the HTTPS server |
| `public_url` | `https://localhost:8443` | the exact scheme, host and port users open, without a path |
| `tls_cert`, `tls_key` | none | PEM files; required unless `insecure_http` is on |
| `insecure_http` | `false` | plain HTTP, for development; only allowed on a loopback `listen` address |
| `http_redirect_listen` | off | extra plain HTTP address, such as `0.0.0.0:80`, that only redirects to `public_url` |
| `database_path` | `./data/db/pavilion.db` | SQLite database, on a local disk |
| `storage_path` | `./data/objects` | encrypted file contents |
| `uploads_path` | `./data/uploads` | unfinished uploads; keep on the same filesystem as `storage_path` |
| `backup_path` | `./data/backups` | database backups |
| `log_path` | `./data/logs/pavilion.log` | log file |

Relative paths start at the working directory.

Requests for a host other than `public_url` are refused, except `/healthz`. Passkeys are bound to the host name, so changing it makes existing passkeys unusable.

Registration, the external API, public links, quotas, file size limits and the backup schedule are settings in the web administration, not in this file.

## Commands

| Command | Purpose |
|---|---|
| `serve` | run the server; the default |
| `cert` | create a self-signed certificate at `tls_cert` and `tls_key`; flags `--host`, `--days`, `--cert`, `--key` |
| `backup` | back up the database; safe while the server runs |
| `restore FILE` | replace the database with a backup; stop the server first |
| `check` | list missing, damaged and unreferenced contents and wrong quota counters; changes nothing and may run beside the server; exit code 1 when something is missing or wrong. With `--delete-unreferenced` (`--yes` skips the question, `--accept-doubtful-database` allows an empty or outdated database) it deletes unreferenced objects while the server is stopped; read [operations](operations.md#delete-unreferenced-objects) first |
| `pair` | join a database and a `storage_path` that the server refuses to use together; see [operations](operations.md#database-and-objects-do-not-match) |
| `health` | request `/healthz` from the local server; exit code 0 when healthy |
| `version` | print the version |

All except `version` accept `--config FILE`. Flags come before operands: `restore --config FILE BACKUP`.
