# Domain name

With your own domain name, browsers trust your server and show no warning. This page uses [Caddy](https://caddyserver.com), which gets a free certificate for you.

## Before you start

| You need | Example |
| --- | --- |
| A finished [installation](install.md) | |
| A domain name that points to your server | `files.example.com` |
| Ports 80 and 443 open to the internet | |

## 1. Set the address

In `.env`, set these lines.

```bash
PAVILION_PUBLIC_URL=https://files.example.com
PAVILION_PUBLISH=127.0.0.1:8443
PAVILION_TRUSTED_PROXY=172.30.0.200
```

The last line is the address that Caddy gets in step 2. It lets Pavilion see the real address of each visitor.

If you made the certificate for another address, remove it and make a new one.

```bash
docker compose down
docker volume rm pavilion_certs
docker compose run --rm cert
```

## 2. Add Caddy

Create a file named `Caddyfile` in the `pavilion` folder. Replace the domain in both places.

```text
files.example.com {
	reverse_proxy https://pavilion:8443 {
		header_up Host {host}
		transport http {
			tls_trust_pool file /pavilion-certs/cert.pem
			tls_server_name files.example.com
		}
	}
}
```

Create a file named `compose.override.yaml` next to it.

```yaml
services:
  caddy:
    image: caddy:2.11.4@sha256:0c994536bddb66445885237f1a5dcc1916bccea922661c76b4e9fc24061f9b52
    restart: unless-stopped
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - certs:/pavilion-certs:ro
      - caddy:/data
    networks:
      default:
        ipv4_address: 172.30.0.200

networks:
  default:
    ipam:
      config:
        - subnet: 172.30.0.0/24

volumes:
  caddy:
```

If your network already uses `172.30.0.0/24`, choose another range here and in `.env`.

If you set `PAVILION_CERTS`, use that folder instead of `certs` in the Caddy volumes.

## 3. Start

```bash
docker compose down
docker compose up -d
```

Open `https://files.example.com`. There should be no warning.

The connection between Caddy and Pavilion uses the certificate from step 1, which lasts one year. Make a new one before it ends, with the commands from step 1, then run `docker compose up -d`. The **Status** tab in **Administration** shows the date.

## Other proxies

You can use another proxy if it does these things.

| Requirement | Why |
| --- | --- |
| Connects to Pavilion with HTTPS | Pavilion does not accept plain HTTP in Docker |
| Sends the public domain as the `Host` header | Other names are refused |
| Serves Pavilion at the root of a domain | A path such as `/pavilion` does not work |
| Adds the visitor's address as the last `X-Forwarded-For` entry | Pavilion slows down repeated wrong passwords per address |

Set `PAVILION_TRUSTED_PROXY` to the address from which your proxy connects, or to a network such as `172.30.0.0/24`. Without it, Pavilion sees every visitor as the proxy itself, so wrong passwords from one person slow down sign in for everyone.

> **Warning:** Trust only the proxy. Anyone else who connects from a trusted address can pretend to be any visitor.
