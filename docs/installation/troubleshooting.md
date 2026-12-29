# Troubleshooting

Look at the log first: `journalctl -u pavilion` or `docker compose logs pavilion`. Every response carries an `X-Request-ID` header that also appears in the log.

| Symptom | Cause and fix |
|---|---|
| `tls_cert and tls_key are required` | Configure a [certificate](certificates.md). |
| `load certificate: ... permission denied` | The service user (`pavilion`, or UID 65532 in Docker) cannot read the key or enter its directory. |
| `load certificate: ... no such file` in Docker | Run `docker compose run --rm cert`, or check `PAVILION_CERTS`. |
| `cert` reports that the file exists | It never overwrites; delete the old pair first. |
| `unknown host; the server only answers to its public_url` | Open exactly `public_url`, including the port, or correct it. |
| Login or saving fails with `forbidden` or `csrf` | The page was opened at an address other than `public_url`, or something between browser and server changes headers. |
| Page says `Frontend not built` | The binary was built without the web application; run `make web server`. |
| `parse config` | The file is not valid JSON or has an unknown key. |
| `insecure_http is only allowed when listen is a loopback address` | Use TLS; plain HTTP is not available on a network address. |
| `bind: permission denied` | Ports below 1024 need `CAP_NET_BIND_SERVICE`; see [installation](README.md). |
| `bind: address already in use` | Another program uses the port; change `listen` or `PAVILION_PUBLISH`. |
| `database schema is newer than this server supports` | An older version was started; see [rollback](operations.md#rollback). |
| `in use by another Pavilion server; stop it first` | Another server process uses the same database, `storage_path` or `uploads_path`. `restore` and `pair` also need the server stopped. |
| `...pavilion.db.lock: permission denied` | A maintenance command ran as root. Give the `.lock` and `.pavilion-lock` files to the service user. |
| `database is in use; stop the server first` | Another program has the database open during `restore`. |
| `there is no database, but storage_path belongs to an existing installation`, `the database belongs to instance ...`, `storage_path contains none of the files`, `the database has no files` | A path is wrong, a disk is not mounted, or the database was lost; see [operations](operations.md#database-and-objects-do-not-match). |
| `the contents of a file are missing from storage_path` in the log | The database is older than the objects, or objects were lost. Run `pavilion-server check`. |
| `read-only file system` | A path is outside the writable directories; see `ReadWritePaths=` or the Docker volumes. |
| No setup token | It is in the journal or Docker log, not in `log_path`. Restart to get a new one. If none appears, an account already exists. |
| Container is `unhealthy` | `docker compose exec pavilion pavilion-server health --config /config/config.json` prints the reason. |
| Certificate was renewed but the old one is served | Wait 30 seconds, then look for `certificate reload failed`. In Docker, mount the directory and not single files. |
| All clients share one address in security events | Docker is hiding it; see [Docker](docker.md#hardening). |
| Forgotten password | Use the recovery key in the web application. The administrator cannot reset it. |
| Two-factor codes are refused | Check that the clocks of the server and the phone are right; more than 30 seconds of difference is too much. |
| Lost authenticator app | Use the recovery key in the web application. It turns two-factor sign-in off. |

## Files that change during an upload

The web application notices when the size or modification date of a file changes during an upload, and when a resumed upload no longer matches the file. It does not notice a program that rewrites a file during one uninterrupted upload and keeps both the size and the date, as some encrypted containers, virtual disks and databases do. The stored file can then contain parts of both versions, although the upload is shown as finished. Close such files in the program that uses them before you upload them.

When you report a problem, remove host names, user names, addresses, tokens and share links from the log.
