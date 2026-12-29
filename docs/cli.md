# Command line client

`pavilion` encrypts and decrypts on your computer and talks to the external API (`/api/v1/external`). Build it with `go build -o bin/pavilion ./cli/cmd/pavilion`; it needs no cgo.

## Login

1. An administrator enables the external API. You create an API token in the web application, one per computer.
2. Run `pavilion login https://cloud.example.com` and paste the token into the hidden prompt.
3. Enter your account password into the second hidden prompt. It unlocks the vault key for this computer and is not stored.

The token is read from the prompt, from `PAVILION_TOKEN`, or from standard input with `--token-stdin`; the password from the prompt, from `PAVILION_PASSWORD`, or with `--password-stdin`. With both flags the token is the first line and the password the second. Neither is accepted as an argument, because other users can see arguments.

| Flag | Meaning |
|---|---|
| `--ca-file FILE` | also trust this PEM certificate authority; its content is stored with the login |
| `--insecure-http` | allow `http://` for a loopback address |
| `--device-name NAME` | name shown in the web application |
| `--token-stdin`, `--password-stdin` | read the token or the password from standard input |

An interrupted login continues with `pavilion login`. Replacing the vault key in the web application removes this device and its token: run `pavilion logout`, create a new token and log in again. If the server ever presents another account key or another vault version, every command stops with exit code 7.

`pavilion logout` deletes the local credentials, unfinished upload states and sync states. After a new login the first sync merges both folders and deletes nothing. The API cannot revoke its own token, so remove the device and the token in the web application.

## Commands

| Command | Purpose |
|---|---|
| `status [--json]` | account, device, scopes, storage |
| `ls [-l] [--json] [PATH]` | list a folder |
| `upload [-r] [--overwrite] LOCAL... REMOTE_FOLDER` | upload; repeat the command to resume |
| `download [-r] [--overwrite] REMOTE [LOCAL]` | download and verify |
| `mkdir [-p] PATH` | create a folder |
| `rename PATH NEW` | `NEW` is a name, or a path starting with `/` to move |
| `rm [-r] [--permanent [--yes]] PATH...` | move to the trash, or delete forever after a confirmation |
| `sync [--dry-run] [--max-delete N] [--allow-empty FOLDER] [--allow-mass-delete] [--discard-replaced] LOCAL REMOTE` | two-way synchronization |

Every command except `login`, `logout` and `status` needs the scope `files:read`. In addition `upload` needs `files:write`, `mkdir` and `upload -r` need `folders:write`, `rename` needs the write scope of the item's kind, `rm` needs `files:delete`, and `sync` needs all of these.

Remote paths start with `/`. Names are compared exactly. The server cannot prevent two items with the same name in one folder; the client then refuses the path and lists the IDs, which work in place of a path: `pavilion download id:0123...`.

`upload` refuses to replace a remote file unless `--overwrite` is given. The old remote version is then not kept, unlike with `sync`.

A download is written to a temporary file next to its destination and gets its final name only after every chunk and the whole file were verified. Existing files are kept unless `--overwrite` is given, and also then if they change during the download. Names that are unsafe on disk are refused: `.`, `..`, separators, control characters, and names reserved by Windows such as `CON`. Symbolic links inside the destination are never followed. While a file is written only you can read it; then it gets the permissions of the file it replaces, or the usual ones. On systems that ignore case, remote names that differ only in case are refused.

The configuration directory is never uploaded or synchronized.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | other failure, or several items failed |
| 2 | wrong usage |
| 3 | not logged in, wrong password, missing scope, or external API disabled |
| 4 | not found, or ambiguous name |
| 5 | already exists, changed by someone else, or mass deletion guard |
| 6 | server unreachable, rate limited or failing |
| 7 | verification failed: changed account key, damaged or forged data |
| 8 | quota, item or file size limit |
| 130 | interrupted |

## Local files

The configuration directory is `pavilion` in the user configuration directory (`~/.config` on Linux), or `PAVILION_CONFIG_DIR`. It must have mode 0700 and its files 0600; looser permissions are refused. On Windows the access rules of the user profile apply instead.

- `credentials.json`: token, device private key, pinned account key. The vault key is not stored; it is opened from the device envelope for each command.
- `uploads/`: state of unfinished uploads. Content and node keys in it are sealed under the vault key.
- `sync/`: state of each synchronized folder: local path, names, sizes, times, and item IDs. It holds no keys and no content hashes. `logout` removes these files.

An operating system keychain is not used. The common libraries need cgo or a running desktop session, which servers and NAS devices do not have. Anyone who can read `credentials.json` can act as this device, so protect the account and use disk encryption.

## Synchronization

`pavilion sync LOCAL REMOTE` runs once and exits; use a timer for regular runs. It compares both folders with the state of the previous run.

| Local | Remote | Result |
|---|---|---|
| new or changed | unchanged or absent | upload; the replaced remote version moves to the server's trash |
| unchanged or absent | new or changed | download; the replaced local version moves to the local trash |
| deleted | unchanged | remote item moves to the server's trash |
| unchanged | deleted | local file moves to the local trash |
| deleted | changed | download; a change wins over a deletion |
| changed | deleted | upload; a change wins over a deletion |
| changed or new | changed or new | nothing if the contents are equal, otherwise both are kept |

- **Conflicts:** the remote version keeps the name. The local version becomes `name (conflict 2026-01-31 120000).ext` and is uploaded too.
- **Replaced remote versions:** before new content replaces a remote file, its current version is copied to `name (replaced 2026-01-31 14.05.09).ext`. After the replacement the copy moves to the server's trash. If a run is interrupted, the next one does this, unless you moved, renamed, edited or restored the copy. If the original was deleted in the meantime, the copy stays as an ordinary file, because it may be the only version left. This applies whatever the dates of the files are. If the local file is older than at the last sync, as after restoring a backup, a notice says so.
- **Quota:** a replaced version counts towards your quota until it leaves the trash, so a large file that changes often needs space for every version. A file that does not fit is reported, the others continue, and the exit code is 8. `--discard-replaced` turns the copies off; replaced remote versions are then lost.
- **Remote changes during a run:** if they affect a file that the run is just transferring or changing, for example one that is replaced during its download, the run plans again, up to three times. The next run picks up all others.
- **Scopes:** the token needs all four scopes: `files:read`, `files:write`, `files:delete` and `folders:write`. This is checked before anything is changed. `--dry-run` only needs `files:read`.
- **Change detection:** a local file counts as changed when its size or modification time differs. If the remote file is unchanged, the contents are compared first when only the inode or its change time differs, as after `chmod` or copying the folder, and when a file of at most 16 MiB has a new modification time but the same size. Comparing downloads the file up to the first different chunk and uploads nothing if the contents are equal; changing the permissions of many large files therefore causes many downloads. A file system without stable inodes repeats this in every run. An edit that restores size and time is found by the change time, but not if the file was also renamed, and not on Windows. Remote files are compared by content ID.
- **Renames** of files are carried over without a new transfer when the other side did not touch the old or new name. They are recognized by inode and creation time, or by comparing contents where there is no creation time. Otherwise a rename is a new file plus a deletion.
- **Local trash:** `.pavilion-trash/<time>/` inside the local folder. It is never uploaded and never emptied automatically. It works only within one file system: if another disk is mounted inside the local folder, remote changes and deletions of files on it are reported as failures. Synchronize such a folder separately.
- **Mass deletion guard:** the run stops before deleting anything if one side became empty, if more than 25 items (`--max-delete`) would be deleted on one side, if that is more than 3 items and over half of all known items, or if at least 3 items are missing from a local folder that is now empty, as with an unmounted disk. If you emptied one folder on purpose, name it with `--allow-empty FOLDER` (relative to the local folder, repeatable, not the local folder itself); it has no effect while the folder holds files. `--allow-mass-delete` turns the whole guard off. `--dry-run` shows the plan and also applies the guard.
- **Skipped with a notice:** symbolic links, special files, unreadable folders, unsafe or duplicate names, items that cannot be decrypted, and paths that are a file on one side and a folder on the other. Nothing at or below them is changed or deleted. Names starting with `.pavilion-` are reserved.
- **Files that change while being read** are not committed. The run reports a failure and the next one tries again.
- **Interrupted runs** are safe to repeat. Unfinished uploads resume, and items that are already equal are recognized by comparing contents. A killed run can leave a file `.pavilion-….tmp` in the folder of a download; the next run removes those that its own sync state created. A killed `pavilion download`, or a lost sync state, leaves them there. They are never uploaded, and you can delete them when no `pavilion` command is running.
- **First run or lost state:** both folders are merged and nothing is deleted. Files with equal names and sizes are downloaded for comparison.
- **Power loss:** renames in the local folder are made durable before the sync state is saved, so old files are not mistaken for new changes. Windows offers no way to do this for folders.
- **After restoring the local folder from a backup, delete the sync state first** (`sync/*.json` in the configuration directory). The next run then merges and deletes nothing. If you forget, restored older files are uploaded and files missing from the backup are deleted remotely, within the limits of the guard. The newer versions and the deleted files are then **only in the server's trash**, so check it before you empty it.
- **Upper and lower case, Unicode forms:** on Windows and macOS, names that differ only in these are treated as equal. Renames that change nothing else are not carried over.
- A lock prevents parallel runs on the same local folder for one configuration directory. Do not synchronize the same folder from two user accounts at once, or nested folders with different targets.

The server is not trusted to report honestly. If it hides or rolls back files, synchronization follows, but the previous local versions stay in the local trash.

### Remaining races

- A replaced version is visible in its folder until the replacement is complete. Another computer that synchronizes just then downloads it, and moves it to its local trash in its next run.
- `download --overwrite` checks the existing file immediately before replacing it, but the two steps are not atomic.
- The API cannot trash an item only if it is unchanged. A remote change in the moment between the client's check and its request goes to the server's trash together with the item, and can be restored there.
- Local files are moved with an operation that never overwrites (Linux, macOS, Windows). File systems without it use a hard link. There, a file saved at that very moment can be lost. FAT and some network file systems offer neither, so a file created at that very moment can also be overwritten.
