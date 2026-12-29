# Pavilion

Self-hosted, end-to-end encrypted personal cloud storage. One Go binary serves the web application and the API over its own TLS and keeps metadata in SQLite and encrypted files on disk. File contents, names and keys are encrypted in the browser or the CLI before they reach the server.

> **Warning: not reviewed yet.** The encryption protocol has not had an independent review by a qualified human. Do not use Pavilion as the only protection for sensitive data, and keep another copy of everything you store in it. See [security](docs/security/README.md).

**Status:** in development, no release yet. Progress is tracked in [docs/development/status.md](docs/development/status.md).

## Quick start with Docker

```sh
cd deployments/docker
cp .env.example .env
mkdir -p config && cp config.example.json config/config.json
docker compose build
docker compose run --rm cert     # self-signed trial certificate
docker compose up -d
docker compose logs pavilion     # shows the setup token for the first account
```

Open <https://localhost:8443> and accept the certificate warning. For anything beyond a trial, use a [real certificate](docs/installation/certificates.md).

## Build from source

Needs Go 1.27, Bun 1.5, Node.js 22.12 or newer, and GNU make. Bun and Node.js are not needed at runtime.

```sh
make            # bin/pavilion-server and bin/pavilion (CLI)
make test
```

## Documentation

- [Installation](docs/installation/README.md): binary with systemd, or [Docker](docs/installation/docker.md)
- [Configuration](docs/installation/configuration.md) and [certificates](docs/installation/certificates.md)
- [Backup, restore, upgrade and rollback](docs/installation/operations.md)
- [Troubleshooting](docs/installation/troubleshooting.md)
- [Security: what the server can see](docs/security/README.md) and the [threat model](docs/security/threat-model.md)
- [External API](docs/api/README.md)
- [Architecture](docs/architecture/README.md) and [development](docs/development/README.md)
- [Changelog](CHANGELOG.md)
