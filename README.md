<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <img alt="Pavilion" width="360px" src="docs/images/logo-light.svg">
  </picture>
</p>
<p align="center">
  <a href="docs/README.md">Documentation</a> •
  <a href="#features">Features</a> •
  <a href="#installation">Installation</a> •
  <a href="#command-line-client">Command line client</a> •
  <a href="#common-issues">Common issues</a>
</p>

<p align="center">Self-hosted, end-to-end encrypted cloud storage.<br>Your files are encrypted on your device before they reach the server, so the files and names it stores are unreadable to it.<br>This has <a href="SECURITY.md#what-encryption-does-not-cover">limits</a> that you should know.</p>

<p align="center"><img src="docs/images/files.png" width="650px" alt="Files in Pavilion"></p>

<table align="center">
  <tr>
    <td><img src="docs/images/preview.png" width="320px" alt="Image preview"></td>
    <td><img src="docs/images/share.png" width="320px" alt="Sharing a folder with a public link"></td>
  </tr>
  <tr>
    <td><img src="docs/images/vault.png" width="320px" alt="An unlocked vault"></td>
    <td><img src="docs/images/files-light.png" width="320px" alt="Grid view in the light theme"></td>
  </tr>
</table>

## Features

### Private by design
* End-to-end encryption with AES-256-GCM, Argon2id and [post-quantum](SECURITY.md#quantum-computers) ML-KEM-1024 key protection
* **Vaults** - folders with their own password that lock again after 5 minutes of inactivity
* A recovery key in case you forget your password
* Passkeys, two-factor sign-in, and a list of your devices and account activity

### Your files
* Upload files and whole folders, download them one by one or as a ZIP
* Previews for images, video, audio, PDF and text
* Starred and recent files, trash, search, list and grid views
* Share with other users or through public links that expire

### For the administrator
* Invites, open or closed registration and per-user quotas
* Scheduled database backups
* Server status, event log and API usage graphs

### Works on your phone
Install it as an app from the browser. It shows up in the share menu of devices that support it.

<p align="center"><img src="docs/images/mobile.png" width="500px" alt="Pavilion on a phone"></p>

## Installation

You need Docker with Compose. The image is [`ghcr.io/papernote/pavilion`](https://github.com/papernote/pavilion/pkgs/container/pavilion), for amd64 and arm64.

```bash
mkdir -p pavilion/config && cd pavilion
files=https://raw.githubusercontent.com/papernote/pavilion/main/deployments/docker
curl -fLO $files/compose.yaml
curl -fL $files/.env.example -o .env
curl -fL $files/config.example.json -o config/config.json
docker compose run --rm cert   # self-signed certificate for trying it out
docker compose up -d
docker compose logs pavilion   # shows the setup token
```

Open <https://localhost:8443>, accept the certificate warning and create the administrator account with the setup token.

To use Pavilion from other machines, set these in `.env` before creating the certificate (see the [installation guide](docs/install.md)):

```bash
# The exact address users open, other host names are refused
PAVILION_PUBLIC_URL=https://files.example.com
PAVILION_PUBLISH=0.0.0.0:443
# Directory with your cert.pem and key.pem, readable by UID 65532
PAVILION_CERTS=./certs
```

## Command line client

The `pavilion` client uploads, downloads and syncs folders. Install the latest [release](https://github.com/papernote/pavilion/releases/latest) on Linux (amd64 or arm64):

```bash
version=$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/papernote/pavilion/releases/latest)
version=${version##*/}
name=pavilion_${version}_linux_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
url=https://github.com/papernote/pavilion/releases/download/$version
curl -fLO $url/$name.tar.gz
curl -fLO $url/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS && tar -xzf $name.tar.gz && sudo install $name/pavilion /usr/local/bin/
```

An administrator has to switch on the external API first, it is off by default. Then create a token in **Settings → API tokens** and connect:

```bash
pavilion login https://files.example.com
pavilion upload -r ./photos /
pavilion sync ./documents /Documents
```

Run `pavilion help` to see all commands.

## Development

You need Go and [Bun](https://bun.sh).

```bash
make        # web app, server and client
make test   # Go and web tests
make lint
```

See the [development guide](docs/development.md) and [how to contribute](CONTRIBUTING.md).

## Common issues

<details>
<summary><strong>The server refuses the host name</strong></summary>

`PAVILION_PUBLIC_URL` has to match the address in your browser exactly, including the port. Change it in `.env` and run `docker compose up -d` again.
</details>

<details>
<summary><strong>Other machines cannot connect</strong></summary>

By default only the machine running Pavilion can connect. Set `PAVILION_PUBLISH` in `.env`, as shown in [Installation](#installation).
</details>

<details>
<summary><strong>The command line client does not trust the certificate</strong></summary>

With a self-signed certificate, copy it out of the container and pass it at login:

```bash
docker compose cp pavilion:/certs/cert.pem .
pavilion login --ca-file cert.pem https://localhost:8443
```
</details>

<details>
<summary><strong>Forgotten password</strong></summary>

Use your recovery key on the sign-in page. Vault passwords cannot be reset, not even by the administrator.
</details>

## License

The source code is licensed under [AGPL-3.0](LICENSE). The logo and other visual assets are [not](LICENCE-ASSETS).
