# Security

> ## Warning: no independent review
>
> The [encryption protocol](../../protocol/encryption/README.md) and its implementations have **not been reviewed by an independent, qualified human**. Reviews by AI agents and passing tests do not replace that. Until it has happened, treat the encryption as experimental: do not rely on it for data whose disclosure would harm you, and keep another copy of your files.

The full analysis is in the [threat model](threat-model.md).

## What the server can see

| Hidden from the server | Visible to the server and its administrator |
|---|---|
| File contents | Usernames, roles, quotas and login times |
| File and folder names, types, descriptions, modification times of the originals | Number of files and folders, the folder tree and which items are starred or trashed |
| Vault, folder, file and share keys | Encrypted sizes, chunk counts, and creation and change times |
| Passwords and recovery keys | Device names, their public keys, IP addresses and browser identifications |
| The secret part of public links | Who shares which item with whom, link expiry, and every access to it |

The password never leaves the client. The server receives a value derived from it with Argon2id and stores only a hash of that. A stolen database still allows guessing weak passwords offline, so use long ones.

The password is enough to sign in on a new device and to open all files there. Two-factor sign-in adds a code from an authenticator app to that. The server checks the code and stores its secret readably, so it stops someone who only learned the password, but not someone who also has the database.

## The main limitation

The server delivers the web application. **A malicious or compromised server can send code that steals keys**, and encryption in the browser cannot prevent that. You trust the server's operator each time you open the page. The CLI does not load code from the server, so it avoids this risk if you obtain it from a trusted source.

## Advice for operators

- Keep the system and Pavilion updated, and use a real certificate.
- Do not add a reverse proxy or a TLS-inspecting CDN; it would be able to change the application's code.
- Keep the external API, open registration and public links off unless you need them. Public links are on by default.
- Store [backups](../installation/operations.md) on another machine and test restoring them.
- After restoring an old backup, revoke tokens, devices and shares again.
- Protect the logs. They hold IP addresses and request paths; the system journal or Docker log also holds the setup token, which is useless once the first account exists.

## Advice for users

- Turn on two-factor sign-in under Settings, Security. Passkeys do not ask for the code.
- Store the recovery key offline. Without it and the password, files are lost. It also gets you back in without the authenticator app and turns two-factor sign-in off, so keep it as safe as the app.
- Look at your devices and the account activity now and then, and remove what you do not know.
- Compare account fingerprints over another channel before sharing sensitive files.
- Remove lost devices and rotate the vault key. This protects future files, not those the device already had access to.

## Reporting a vulnerability

Report it privately to the maintainer, not in a public issue. A contact address must be added here before the first release.
