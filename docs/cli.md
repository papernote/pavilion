# Command line

The `pavilion` program lets you upload, download and sync files from a Linux terminal. Releases are available for amd64 and arm64.

## Install

Copy these lines into a terminal.

```bash
version=$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/papernote/pavilion/releases/latest)
version=${version##*/}
name=pavilion_${version}_linux_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
url=https://github.com/papernote/pavilion/releases/download/$version
curl -fLO $url/$name.tar.gz
curl -fLO $url/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS && tar -xzf $name.tar.gz && sudo install $name/pavilion /usr/local/bin/
```

Check that it works with `pavilion version`.

## Prepare the server

1. An administrator opens **Administration**, then **External API**, and turns it on. It is off by default.
2. You open **Settings**, then **API tokens**, and choose **Create token**.
3. Give it the permissions **Read files**, **Write files**, **Delete** and **Write folders**.
4. Copy the token. It is shown only once.

A token works on one computer. Create one for each computer. It ends after 90 days unless you choose another time.

## Connect

Replace the address with your own.

```bash
pavilion login https://files.example.com
```

Paste the token, then enter your account password. The password is not saved on the computer. Run `pavilion status` to see that you are connected.

### Test certificate

If your server uses its own test certificate, run this in the server folder.

```bash
docker compose cp pavilion:/certs/cert.pem .
```

Then give that file to the login.

```bash
pavilion login --ca-file cert.pem https://localhost:8443
```

## Everyday commands

Paths on the server start with `/`, which means **My Files**.

| Task | Command |
| --- | --- |
| List a folder | `pavilion ls /Documents` |
| Upload a file | `pavilion upload report.pdf /Documents` |
| Upload a folder | `pavilion upload -r photos /` |
| Download a file | `pavilion download /Documents/report.pdf` |
| Download a folder | `pavilion download -r /Photos backup` |
| Create a folder | `pavilion mkdir -p /Work/2027` |
| Rename or move | `pavilion rename /Documents/report.pdf final.pdf` |
| Move to trash | `pavilion rm /Documents/final.pdf` |

> **Warning:** `pavilion upload --overwrite` replaces a file on the server and keeps no old version.

Add `-h` after any command to see its options.

The command line cannot share files. If you upload or sync into a folder whose share [takes new files](sharing.md#share-new-files-too), they are shared the next time you open Pavilion in a browser.

## Sync a folder

Sync keeps a folder on your computer and a folder on the server the same. Both folders must exist.

```bash
pavilion mkdir /Documents
pavilion sync --dry-run ~/Documents /Documents
pavilion sync ~/Documents /Documents
```

Skip the first line if the server folder is already there. The `--dry-run` line shows what would happen without changing anything.

| Situation | What happens |
| --- | --- |
| A file changed on one side | It is copied to the other side |
| A file was deleted on one side | It is deleted on the other side |
| One side changed a file and the other deleted it | The changed file is kept |
| Both sides changed a file | Both versions are kept, one with "conflict" in its name |

Files that sync removes from your computer go to the `.pavilion-trash` folder inside the synced folder. Files that sync removes from the server go to the Pavilion trash.

### Sync stopped to protect your files

Sync stops if it sees an unusual number of deletions, for example when a disk is not mounted. Check the folders first. If the deletions are correct, run the command again with the option that the message names.

### Sync on a schedule

Each run syncs once. To run it every 15 minutes, type `crontab -e` and add this line with your own folder.

```text
*/15 * * * * /usr/local/bin/pavilion sync /home/you/Documents /Documents
```

## Disconnect

```bash
pavilion logout
```

Then open **Settings** in the web app and remove the device and its token. Logout alone does not revoke them.

Your login is saved in `~/.config/pavilion`. Keep that folder private.
