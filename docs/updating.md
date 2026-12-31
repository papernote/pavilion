# Updating

## Update the server

1. Read the [release notes](https://github.com/papernote/pavilion/releases).
2. Make a [full backup](backup.md).
3. Run these commands in your `pavilion` folder.

```bash
docker compose pull
docker compose up -d
```

Pavilion upgrades its database by itself and saves a copy of it first. People with an open page are asked to reload.

## Choose a version

By default you get the newest release. To stay on one version, set it in `.env`. Replace `v1.0.0` with the release you want.

```bash
PAVILION_IMAGE=ghcr.io/papernote/pavilion:v1.0.0
```

## Go back to an older version

> **Warning:** Everything added or changed after the update is lost.

An older version refuses to open a newer database, so it also needs the data from before the update.

1. Set the old version in `.env`, as described above.
2. [Restore the full backup](backup.md#restore-a-full-backup) you made before updating.

## Update the command line program

Run the [install commands](cli.md) again.
