# Configuration

Most people only need the `.env` file. Limits and sharing rules are set in the web app, see [Administration](administration.md).

## The .env file

Run `docker compose up -d` after changing it.

| Name | What it does | Example |
| --- | --- | --- |
| `PAVILION_PUBLIC_URL` | The exact address that users open | `https://files.example.com` |
| `PAVILION_PUBLISH` | Where the server listens on your machine | `127.0.0.1:8443` |
| `PAVILION_IMAGE` | Which version to run | `ghcr.io/papernote/pavilion:latest` |
| `PAVILION_CERTS` | Folder with your own certificate, optional | `./certs` |
| `PAVILION_TRUSTED_PROXY` | Address or network of your [proxy](reverse-proxy.md), optional | `172.30.0.200` |
| `PAVILION_MEMORY_TARGET` | Memory the server tries to stay below, optional. The default is `768MiB`. | `512MiB` |

Always set `PAVILION_PUBLISH`. Without it, Docker opens a random port on every network of your machine.

## The config.json file

The file `config/config.json` is already set up for Docker. Each value can also be set as an environment variable, such as `PAVILION_LOG_PATH`.

| Key | Meaning |
| --- | --- |
| `listen` | Address and port inside the container |
| `public_url` | Public address |
| `tls_cert` and `tls_key` | Certificate files |
| `http_redirect_listen` | Port that sends HTTP visitors to HTTPS |
| `trusted_proxy` | Address or network of a proxy whose `X-Forwarded-For` header is believed. Empty trusts none. |
| `insecure_http` | Allows plain HTTP on the local machine only, for development |
| `database_path` | Database file |
| `storage_path` | Stored files |
| `uploads_path` | Unfinished uploads |
| `backup_path` | Database backups |
| `log_path` | Log file. At 10 MB it is renamed, and the last 5 are kept. If renaming fails, it stops growing at 20 MB. `docker compose logs` keeps about the last 30 MB. |

## Server commands

Run a command like this.

```bash
docker compose run --rm pavilion check --config /config/config.json
```

| Command | What it does |
| --- | --- |
| `serve` | Runs the server |
| `cert` | Creates a test certificate. It never replaces existing files. |
| `backup` | Backs up the database |
| `restore` | Replaces the database with a backup. Stop the server first. |
| `check` | Compares the database with the stored files |
| `pair` | Joins a database and file storage that come from different places |
| `health` | Checks that the running server answers |
| `version` | Shows the version |
