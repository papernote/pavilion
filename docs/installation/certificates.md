# Certificates

Pavilion serves TLS 1.3 only, with the PEM files from `tls_cert` (the certificate followed by its intermediates) and `tls_key`. It does not request certificates itself.

## Automatic reload

The server checks both files every 30 seconds and loads a changed pair without a restart. If loading fails, for example because only one file has been replaced so far, it keeps the previous certificate, logs one warning per change, and tries again at every check. A successful load logs `certificate reloaded`.

## Renewal with an ACME client

Files under `/etc/letsencrypt/live` are symlinks that only root can read, so copy them in a deploy hook. For certbot, save this as an executable file in `/etc/letsencrypt/renewal-hooks/deploy/`:

```sh
#!/bin/sh
set -e
dir=/etc/pavilion/tls
owner=pavilion
install -m 0600 -o "$owner" -g "$owner" "$RENEWED_LINEAGE/privkey.pem" "$dir/key.pem.new"
install -m 0644 -o "$owner" -g "$owner" "$RENEWED_LINEAGE/fullchain.pem" "$dir/cert.pem.new"
mv "$dir/key.pem.new" "$dir/key.pem"
mv "$dir/cert.pem.new" "$dir/cert.pem"
```

For Docker, use the `PAVILION_CERTS` directory and `owner=65532`. The hook only runs at renewals; for the first certificate, copy the files by hand or run the hook with `RENEWED_LINEAGE` set.

Pavilion does not answer ACME HTTP challenges. Use a DNS challenge, or certbot's standalone mode while port 80 is free.

## Self-signed

`pavilion-server cert` creates a one-year certificate for `localhost`, the loopback addresses and the host in `public_url`; add more with `--host nas.lan,192.168.1.10`. It does not overwrite files, so delete the old pair to renew.

Use it for trials only. Accepting a browser warning gives no protection against someone who intercepts the first connection, and that attacker could replace the application's code. Passkeys and installing the web app may also not work until the certificate is trusted.

On a private network, a certificate from your own CA that is installed on every device, or a DNS challenge for a real domain, avoids this.
