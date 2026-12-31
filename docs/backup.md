# Backup and restore

> **Warning:** The backups that Pavilion makes by itself contain the database only. They do not contain your files. Make a full backup to be safe.

| Kind | Contains | Made by |
| --- | --- | --- |
| Full backup | Files, database and certificate | You, with the commands below |
| Database backup | Accounts, names, shares and settings | Pavilion, every 24 hours by default |
| Pre-update backup | The same as a database backup | Pavilion, before an update changes the database. It is never removed automatically. |

Run all commands in your `pavilion` folder.

## Make a full backup

Pavilion is stopped for a short time, so that the files and the database match.

```bash
docker compose stop
docker run --rm \
  -v pavilion_db:/v/db \
  -v pavilion_files:/v/files \
  -v pavilion_certs:/v/certs \
  -v pavilion_backups:/v/backups \
  -v "$PWD":/out \
  alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e \
  tar -czf /out/pavilion-backup.tar.gz -C /v .
docker compose start
```

Now copy these to another machine or drive.

| Copy | Why |
| --- | --- |
| `pavilion-backup.tar.gz` | Your data |
| `.env`, `compose.yaml` and the `config` folder | Your setup |
| `certs`, `Caddyfile` and `compose.override.yaml`, if you have them | Your certificate and domain setup |

Keep the backup private. Test a restore from time to time.

## Restore a full backup

> **Warning:** This replaces everything on the server with the backup. Changes made after the backup are lost.

Put your setup files and `pavilion-backup.tar.gz` in the `pavilion` folder. Then run these commands. They also work on a new machine.

```bash
docker compose down
docker compose create
docker run --rm \
  -v pavilion_db:/v/db \
  -v pavilion_files:/v/files \
  -v pavilion_certs:/v/certs \
  -v pavilion_backups:/v/backups \
  -v "$PWD":/in:ro \
  alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e \
  sh -c 'find /v -mindepth 2 -delete && tar -xzf /in/pavilion-backup.tar.gz -C /v'
docker compose up -d
```

If the new machine has another address, [change the address](install.md#change-the-address-later) afterwards.

## Database backups

Choose **Back up now** on the **Backups** tab, or wait for the next scheduled one. To copy them off the server, run this.

```bash
docker compose cp pavilion:/data/backups ./database-backups
```

### Restore the database only

Use this if the database is damaged but your files are fine. Replace `FILE.db` with the name of a backup.

```bash
docker compose stop pavilion
docker compose run --rm pavilion restore --config /config/config.json /data/backups/FILE.db
docker compose up -d
```

The previous database is kept next to the new one.

| Files that you | After the restore |
| --- | --- |
| Added after the backup | Are missing from the app. Their data stays on the disk, but only a newer database can show it. |
| Deleted for good after the backup | Appear again, but cannot be opened. Delete them once more. |

Items that were in the trash when the backup was made may be [deleted automatically](files.md#delete) soon after the restore, because their time has passed.

## Check your data

This compares the database with the stored files and reports problems. It changes nothing.

```bash
docker compose run --rm pavilion check --config /config/config.json
```

After a full restore, it should report nothing missing, damaged or unreferenced. After restoring only the database, files deleted since the backup are reported as missing until you delete them again.

> **Warning:** After restoring an older database, newer files are reported as unreferenced. Do not use `-delete-unreferenced` then, or those files are destroyed for good.
