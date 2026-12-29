# Installation

> The encryption protocol has not had an independent human review. Read [security](../security/README.md) before storing sensitive data.

Pavilion needs a 64-bit Linux machine, a disk for the data and a TLS certificate. It terminates TLS itself; do not put a reverse proxy in front of it. Use [Docker](docker.md), or the binary as described here.

## Binary with systemd

Get `pavilion-server` from a release archive (check it with `sha256sum -c --ignore-missing SHA256SUMS`) or build it with `make web server`. Run as root, from the unpacked archive. In a source checkout the binary is in `bin/` and the other two files are in `docs/installation/`.

```sh
useradd --system --home-dir /var/lib/pavilion --shell /usr/sbin/nologin pavilion
install -m 0755 pavilion-server /usr/local/bin/
install -d -m 0750 -g pavilion /etc/pavilion
install -d -m 0750 -o pavilion -g pavilion /etc/pavilion/tls
install -m 0640 -g pavilion config.example.json /etc/pavilion/config.json
install -m 0644 pavilion.service /etc/systemd/system/
```

Edit `/etc/pavilion/config.json`. `public_url` must be exactly the address users open. All keys are in the [configuration reference](configuration.md).

Install a [certificate](certificates.md), or create a self-signed one for a trial:

```sh
runuser -u pavilion -- pavilion-server cert --config /etc/pavilion/config.json
```

Start it:

```sh
systemctl daemon-reload
systemctl enable --now pavilion
curl -k https://127.0.0.1:8443/healthz    # {"status":"ok"}
```

The unit runs without privileges and can only write to `/var/lib/pavilion` and `/var/log/pavilion`. If you move data elsewhere, add `ReadWritePaths=`. For port 443, set `listen` to `0.0.0.0:443` and both capability lines in the unit to `CAP_NET_BIND_SERVICE`.

Run maintenance commands as the `pavilion` user. Files created by root would be unreadable for the service.

## First account

While no account exists, the server prints a **setup token** to stderr at every start. It is not written to `log_path`. A restart replaces it.

```sh
journalctl -u pavilion -o cat | grep -A 2 'setup token'                   # binary
docker compose logs --no-log-prefix pavilion | grep -A 2 'setup token'    # Docker
```

Open `public_url`, enter the token and create the account. It becomes the administrator. Store the **recovery key** shown during setup offline: the server cannot reset a password or recover files. Later users need an invite, unless the administrator opens registration.

## Log file

The server logs to stderr and to `log_path`. At 10 MiB it renames the file to `pavilion.log.1` and keeps five old files, so no logrotate rule is needed.

Next: set up [backups](operations.md).
