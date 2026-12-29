# Docker

Needs Docker with Compose v2. No image is published yet, so build it from a checkout. All commands run in `deployments/docker`.

```sh
cp .env.example .env
mkdir -p config && cp config.example.json config/config.json
docker compose build
```

`.env` sets the public address, the published port and the certificate location. `config/config.json` holds the paths inside the container and normally needs no change.

## Trial with a self-signed certificate

```sh
docker compose run --rm cert
docker compose up -d
docker compose ps          # becomes "healthy"
docker compose logs pavilion
```

Open <https://localhost:8443>. The log contains the [setup token](README.md#first-account). The `cert` service never overwrites a certificate.

## Real certificate and network access

Put a certificate for your host name into a directory that UID 65532, the container user, can read:

```sh
sudo install -d -m 0750 -o 65532 -g 65532 certs
sudo install -m 0644 -o 65532 -g 65532 /path/to/fullchain.pem certs/cert.pem
sudo install -m 0600 -o 65532 -g 65532 /path/to/privkey.pem certs/key.pem
```

Then set in `.env` and run `docker compose up -d`:

```sh
PAVILION_PUBLIC_URL=https://files.example.com
PAVILION_PUBLISH=0.0.0.0:443
PAVILION_CERTS=./certs
```

Docker's published ports bypass host firewalls such as ufw. Renewed files are [picked up automatically](certificates.md). Mount the directory, not single files, or replaced files stay invisible to the container.

## Storage

| Volume | Path | Content |
|---|---|---|
| `./config` | `/config` | configuration, read-only |
| `certs` or `PAVILION_CERTS` | `/certs` | certificate and private key, read-only for the server |
| `db` | `/data/db` | SQLite database |
| `files` | `/data/files` | `objects/` and `uploads/` |
| `backups` | `/data/backups` | database backups |
| `logs` | `/data/logs` | log files, rotated at 10 MiB, five kept |

Keep `objects` and `uploads` in one volume, so that finishing an upload is a rename and not a copy. To use host directories, replace the volume names in `compose.yaml` with paths owned by UID 65532. The database needs a local disk; SQLite is not safe on NFS or SMB.

`docker compose down` keeps the volumes. **`docker compose down -v` deletes all data.**

## Hardening

The image has no shell or package manager. The container runs as UID 65532 with a read-only root filesystem, no capabilities and `no-new-privileges`. The health check is `pavilion-server health`. On stop the server lets running requests finish for up to 30 seconds; Compose waits 45.

Depending on Docker's network mode, connections may appear to come from the bridge gateway instead of the real client. Rate limits and security events then treat those clients as one address.

## Image for another architecture

```sh
docker build --platform linux/arm64 -f deployments/docker/Dockerfile -t pavilion:arm64 .   # from the repository root
```

The binary is cross-compiled, so no emulation is needed. To update the pinned base images, change the tag and digest in the Dockerfile together; `docker buildx imagetools inspect IMAGE:TAG` prints the digest.
