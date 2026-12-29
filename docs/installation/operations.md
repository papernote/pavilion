# Backup, restore, upgrade and rollback

## What to back up

| Data | Needed |
|---|---|
| Database backups in `backup_path` | yes |
| `storage_path` (`objects/`) | yes; **no database backup contains file contents** |
| Configuration, certificate and private key | yes, or be able to recreate them |
| `uploads_path` | no; unfinished uploads must be started again |

The server backs up the database every 24 hours and keeps the last 7 of these; administrators can change both. It never deletes scheduled backups of another installation, or any while the database has no users, because they may be the only copy of a lost database. Manual and pre-migration backups are never deleted automatically. Never copy the live `pavilion.db` file yourself, because recent changes may still be in its `-wal` file.

These backups are on the same machine. Copy them and `objects/` to another one. A backup holds no plaintext, but it contains metadata and password-protected keys, so keep it private. The hidden file `objects/.pavilion-instance` connects the objects with their database; include it.

**Users need their own password or recovery key.** No backup can replace them.

## Order: database first, then objects

An object never changes after it is stored, and it is deleted when no file uses it.

- **Database first (correct).** Every object the database copy refers to existed at that moment. Objects added later are harmless extras. The only gap is a file permanently deleted, or replaced by a new version, between the two steps: the restored database lists the old content, but it is missing.
- **Objects first (wrong).** Every file uploaded between the two steps is in the database copy but has no contents in the backup.

To close the remaining gap, stop the server during the backup, or take one atomic filesystem snapshot of both. Alternatively, copy objects incrementally without deleting from the copy, which keeps everything an earlier run saved. An older database backup only works fully with objects from the same time, so do not remove objects from the copy while you keep database backups that need them.

## Back up

Binary, as root, with the server running:

```sh
runuser -u pavilion -- pavilion-server backup --config /etc/pavilion/config.json
rsync -a /var/lib/pavilion/backups/ /mnt/backup/pavilion/backups/
rsync -a --exclude=.tmp /var/lib/pavilion/objects/ /mnt/backup/pavilion/objects/
rsync -a /etc/pavilion/ /mnt/backup/pavilion/etc/
```

Docker, in `deployments/docker`:

```sh
mkdir -p backup
docker compose exec -T pavilion pavilion-server backup --config /config/config.json
docker run --rm --volumes-from "$(docker compose ps -aq pavilion):ro" -v "$PWD/backup:/out" \
  alpine:3.23 tar -C /data -cf /out/pavilion-data.tar backups files/objects
```

Also copy `.env`, `config/` and the certificate. If `tar` reports that a file vanished, it was deleted during the backup. For large stores, run `rsync` on the host against the volume directory instead of writing a full archive.

Check a backup by restoring it on another machine from time to time.

## Restore

`restore` checks the integrity and schema of the backup, refuses to run while the server uses the database, and keeps the replaced database beside the new one as `pavilion.db.before-restore-TIME`. Delete that file once everything works.

Binary, as root:

```sh
systemctl stop pavilion
rsync -a /mnt/backup/pavilion/objects/ /var/lib/pavilion/objects/
rsync -a /mnt/backup/pavilion/backups/ /var/lib/pavilion/backups/
chown -R pavilion:pavilion /var/lib/pavilion
runuser -u pavilion -- pavilion-server restore --config /etc/pavilion/config.json \
  /var/lib/pavilion/backups/pavilion-TIME-manual.db
systemctl start pavilion
```

On a new machine, follow the [installation](README.md) up to starting the service first, restore `/etc/pavilion`, and create `/var/lib/pavilion` with `install -d -m 0700 -o pavilion -g pavilion`.

Docker, on an existing or a new installation with `.env`, `config/` and the certificate in place:

```sh
docker compose stop
docker compose create
docker run --rm --volumes-from "$(docker compose ps -aq pavilion)" -v "$PWD/backup:/in:ro" \
  alpine:3.23 tar -C /data -xpf /in/pavilion-data.tar
docker compose run --rm pavilion restore --config /config/config.json /data/backups/pavilion-TIME-manual.db
docker compose up -d
```

After restoring an older database:

- **Do not delete files permanently or empty the trash until you are sure which database you keep.** Both databases use the same objects. A file deleted under the restored database is also lost for the previous one, including copies of it that only the previous one lists. Replacing a file with a new version deletes its old contents in the same way. This also applies after a snapshot of the disk was rolled back.
- Files uploaded after the backup are no longer listed. The server never deletes their contents by itself, so you can still go back to the previous database.
- Everything revoked or changed since then is back: old passwords and two-factor settings, removed devices, sessions, API tokens, shares and links. Review and revoke them again, especially after a security incident.
- Files that were permanently deleted or got new content since then are listed, but their old contents are gone, unless the backup still has their objects. Opening them reports that the contents are no longer available. Upload a new version or delete them.

List the affected files, also while the server runs:

```sh
runuser -u pavilion -- pavilion-server check --config /etc/pavilion/config.json                  # binary
docker compose exec pavilion pavilion-server check --config /config/config.json                  # Docker
```

`missing` and `damaged` lines name a content ID and its user; the server does not know file names. `unreferenced` objects belong to no file in this database. The last two lines contain the totals.

### Delete unreferenced objects

Unreferenced objects take up space until you delete them. **After a restore they include every file uploaded after the backup. Once deleted, those files are lost, even if you go back to the newer database.** Make sure that you do not need that database any more, and stop the server:

```sh
systemctl stop pavilion                                                                          # binary
runuser -u pavilion -- pavilion-server check --config /etc/pavilion/config.json --delete-unreferenced
systemctl start pavilion

docker compose stop                                                                              # Docker
docker compose run --rm pavilion check --config /config/config.json --delete-unreferenced
docker compose up -d
```

The command shows the number and size and asks for confirmation; `--yes` skips the question. It keeps objects younger than 24 hours, and refuses to run beside the server or when the database and `storage_path` do not carry the same ID.

It also refuses, even with `--yes`, when the database has no users, lists no contents, or lists contents that are missing from `storage_path`, because that is typical of a wrong or outdated database. If you are sure that this is the database you keep, for example because files were deleted between the backup and the restore, add `--accept-doubtful-database`.

## Database and objects do not match

The database and `storage_path` carry the same random ID. The server refuses to start when the IDs differ, or when there is no database but `storage_path` was already used. Nothing is changed in that case. Usually a path is wrong, a disk or volume is not mounted, or the database was lost:

1. Correct `database_path`, `storage_path` or the mount.
2. If the database was lost, `restore` its newest backup from `backup_path`.

Backups of the same installation contain the same ID, so restoring one works, also on a new machine with the restored objects. If `.pavilion-instance` was not copied, the server recognizes its objects by their content IDs and creates the file again.

Only if you really want to use the two together, for example to start again with an empty database, stop the server and run `check` and then `pair`:

```sh
runuser -u pavilion -- pavilion-server pair --config /etc/pavilion/config.json                   # binary
docker compose run --rm pavilion pair --config /config/config.json                               # Docker
```

`pair` writes the ID of the database into `storage_path`. It deletes nothing; objects the database does not know stay until you [delete them](#delete-unreferenced-objects).

## Upgrade

1. Read the [changelog](../../CHANGELOG.md).
2. Make a full backup, including objects.
3. Replace the program:
   - Binary: `systemctl stop pavilion`, install the new `pavilion-server`, `systemctl start pavilion`. Keep the old binary.
   - Docker: tag the old image, for example `docker tag pavilion:local pavilion:previous`; update the checkout; then `docker compose build` and `docker compose up -d`.
4. Check the log for `server started` and the new version.

Schema migrations run at start. The server first writes a `pre-migration` backup of the database and does not migrate if that fails. Each migration is one transaction.

## Rollback

**Never run an older version on a database that a newer one has used.** An older server refuses to start when the schema is newer, but it cannot detect every difference. To go back:

1. Stop the server.
2. Copy `objects/` if you need files uploaded since the upgrade.
3. With the **old** program, `restore` the backup made before the upgrade: your manual one or the `pre-migration` one.
4. Start the old program (Docker: set `PAVILION_IMAGE=pavilion:previous` in `.env`).

Everything changed since that backup is lost, as described under [restore](#restore).
