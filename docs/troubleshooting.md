# Troubleshooting

If you run the server, the log often shows the cause.

```bash
docker compose logs pavilion
```

## Installation

### "unknown host; the server only answers to its public_url"

The address in your browser differs from `PAVILION_PUBLIC_URL`. Make them match, including the port, and run `docker compose up -d`.

### Other devices cannot connect

Set `PAVILION_PUBLISH` to `0.0.0.0:8443` and check your firewall. See [Installation](install.md).

### The browser warns about the certificate

This is normal with a test certificate. To remove the warning, use a [domain name](reverse-proxy.md).

### "key.pem: file exists"

A certificate is already there. To make a new one, see [Change the address later](install.md#change-the-address-later).

### "copy .env.example to .env first"

The `.env` file is missing or has no `PAVILION_PUBLIC_URL`. Run the command in your `pavilion` folder.

### The setup token is not correct

Copy it again from the log. A new token may appear after a restart, so use the latest one.

## Signing in

### Forgot password

Use your [recovery key](account.md#forgot-your-password).

### Lost the phone with the authenticator app

Choose **Lost your authenticator app? Use your recovery key**.

### Sign in makes me wait

This happens after many wrong attempts. Wait a minute. After many wrong authenticator codes it can take up to 15 minutes. Your account is not locked.

### A passkey does not work

Passkeys need a domain name, and work only at the address where you made them.

## Files

### An upload stopped

Choose **Select file** and pick the same file. See [Files](files.md#an-upload-was-interrupted).

### A large download fails

Firefox and Safari have limits for large files. Use Chrome, or the [command line](cli.md).

### No space left

Empty the **Trash**, because it still uses space. Or ask your administrator for a higher limit.

### The disk of the server is full

Discard unfinished uploads and empty the **Trash**. If that fails with the same message, the administrator must first free some space on the disk, because deleting also needs a little. Unfinished uploads that nobody continues are removed after 7 days.

## Command line

### The program cannot log in

Check that **External API** is on in **Administration** and that the token has not ended.

### The certificate is not trusted

Log in with `--ca-file`. See [Test certificate](cli.md#test-certificate).

### "does not exist" when syncing

Create the server folder first with `pavilion mkdir`.

## Still stuck

[Open an issue](https://github.com/papernote/pavilion/issues) and include the version and the log lines. Never post your password, recovery key, setup token or API token.
