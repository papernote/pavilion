# Threat model

## Assets

File contents, file and folder names and other private metadata, vault/node/content keys, account credentials, availability of stored data.

## Adversaries and outcomes

| Adversary | Protected | Not protected |
|---|---|---|
| Network attacker | Everything, through TLS and E2EE | Traffic timing and volume |
| Stolen disk, database or backup | Contents, names, keys | Operational metadata; two-factor secrets; offline guessing of weak passwords against the password envelope (slowed by Argon2id) |
| Curious administrator | Contents, names, keys | Operational metadata |
| Someone with the account password only, two-factor sign-in off | Nothing | The whole account: a new device opens the vault with the password |
| Someone with the account password only, two-factor sign-in on | Files and account metadata: the sign-in needs a code | That the password is right; with the database as well, everything |
| Someone with the recovery key and the username | Nothing | The whole account; two-factor sign-in does not apply |
| Holder of a stolen API token | Files, unless the bound device key is also stolen | Actions allowed by its scopes, including overwriting and deletion |
| Another user | Everything not shared with them | Whether a username exists, to logged-in users, and to anyone while registration is open |
| Holder of a public link or share | All other files | The shared files and their descriptions; with a colluding server they can also forge their content |
| Removed device | Files created after a vault key rotation | Files whose keys it kept; with a colluding server, new incoming shares |
| **Malicious or compromised server** | Data at rest against passive reading | See below |
| Malware or XSS on a user device | Nothing | Everything the unlocked client can reach |

## Critical limitation: the server delivers the client

E2EE in a web application **cannot protect against a server that replaces the application's JavaScript** with code that steals keys. A strict Content Security Policy limits injected scripts; it does not help when the server itself is hostile. Users who need protection from their server should use the CLI obtained and verified independently.

Public links are not anonymous toward the server: if a signed-in user opens one, the browser may send the session cookie with the page itself, because `__Host-` cookies apply to every path. API requests from that page carry no cookies.

A malicious server can also withhold or delete data, roll back to older valid states, rearrange the folder tree, and offer substituted public keys. A user's own devices detect a substituted account key, because the password authenticates the vault. Users detect substituted keys of other people only by comparing account fingerprints over another channel.

## Roadmap

1. Reproducible frontend builds with published asset hashes.
2. Signed releases of the server, CLI and frontend bundle.
3. Signed desktop and mobile clients, or a browser extension, shipped independently of the server.
4. Rollback detection through a signed, monotonic vault state.
5. Key transparency or cross-device pinning of recipients' keys.

## Release gate

Production E2EE must not be released until the encryption protocol has been **reviewed by an independent, qualified human** and the interoperability tests pass. Review by an AI agent is useful preparation and does not satisfy this gate.
