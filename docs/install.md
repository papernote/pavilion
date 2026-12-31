# Installation

You need a Linux machine (amd64 or arm64) with [Docker and Docker Compose](https://docs.docker.com/engine/install/).

## 1. Get the files

```bash
mkdir -p pavilion/config && cd pavilion
files=https://raw.githubusercontent.com/papernote/pavilion/main/deployments/docker
curl -fLO $files/compose.yaml
curl -fL $files/.env.example -o .env
curl -fL $files/config.example.json -o config/config.json
```

Run all later commands in this `pavilion` folder.

## 2. Choose your address

Decide how people will reach the server. Do this now, because the certificate is made for this address.

Edit the `.env` file.

| You want to use Pavilion | `PAVILION_PUBLIC_URL` | `PAVILION_PUBLISH` |
| --- | --- | --- |
| Only on this machine, to try it | `https://localhost:8443` | `127.0.0.1:8443` |
| On your home network | `https://192.168.1.20:8443` | `0.0.0.0:8443` |
| With a domain name (recommended) | `https://files.example.com` | `127.0.0.1:8443` |

Replace `192.168.1.20` with the address of your machine. For a domain name, finish this page and then follow [Domain name](reverse-proxy.md).

The server only answers to the exact address in `PAVILION_PUBLIC_URL`.

## 3. Create a certificate

```bash
docker compose run --rm cert
```

This makes a test certificate that lasts one year. Your browser will warn you about it, because no one else has confirmed it.

## 4. Start Pavilion

```bash
docker compose up -d
```

## 5. Create the first account

Show the setup token.

```bash
docker compose logs pavilion
```

Open your address in a browser and accept the certificate warning. Enter the setup token and follow [Getting started](getting-started.md).

> **Warning:** Do this right away. Anyone who has the setup token can become the administrator.

## 6. Set a storage limit

New users have no storage limit, so one person can fill the disk. Before you invite people, open **Administration**, then **Settings**, and set **Storage limit of new users**.

## Change the address later

Edit `.env`, then make a new certificate.

```bash
docker compose down
docker volume rm pavilion_certs
docker compose run --rm cert
docker compose up -d
```

Your files and accounts stay. Passkeys made for the old address stop working.

## Use your own certificate

If you already have a certificate, place `cert.pem` and `key.pem` in a folder named `certs`. Let the server read them.

```bash
sudo chown -R 65532:65532 certs
```

Add this line to `.env` and run `docker compose up -d`.

```bash
PAVILION_CERTS=./certs
```

Pavilion notices renewed certificate files by itself.

## Next steps

[Invite people](administration.md) and [set up backups](backup.md).
