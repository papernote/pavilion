# Development

Needs Go 1.27, Node.js 22.12 or newer (CI and Docker use 26), GNU make, and a C compiler for the race detector. Read the [architecture](../architecture/README.md) and the [threat model](../security/threat-model.md) first. Current progress is in [status.md](status.md).

## Make targets

| Target | Result |
|---|---|
| `make` | web application, then `bin/pavilion-server` and `bin/pavilion` |
| `make web`, `make server`, `make cli` | one part; `server` embeds whatever `make web` built last |
| `make test` | Go tests with the race detector, and web tests |
| `make lint` | gofmt, go vet, type check and ESLint |
| `make vectors` | committed test vectors, and fresh random data exchanged between Go and TypeScript in both directions |
| `make release` | static archives for Linux amd64 and arm64 with `SHA256SUMS`, in `bin/release` |
| `make docker` | image `pavilion:VERSION` |

The version comes from `git describe`; override it with `make VERSION=1.2.3 ...`.

## Running locally

```sh
make server
bin/pavilion-server cert
PAVILION_TLS_CERT=data/tls/cert.pem PAVILION_TLS_KEY=data/tls/key.pem bin/pavilion-server
cd web && npm run dev      # in another terminal
```

Vite forwards `/api` to `https://localhost:8443`. Set `PAVILION_DEV_SERVER` to the public URL of another server to use that one instead. With `PAVILION_TLS_CERT` and `PAVILION_TLS_KEY` set, Vite serves HTTPS too, which browsers require for any address other than `localhost`. The session cookies need HTTPS or `localhost`. Test security headers and the content security policy against the built application on port 8443, because the Vite server does not send them.

## Rules

- Do not add a dependency without a reason in the architecture document.
- Never edit a released migration. Add the next numbered file in `server/migrations`; it must preserve all user data.
- A change to the encryption protocol is a breaking, security-sensitive change: update `protocol/encryption`, the vectors and both implementations together, under a new version number. Existing data must stay readable.
- Never log or store plaintext names, keys, tokens or passwords on the server.

## Languages

The web application takes its text from typed catalogs in `web/src/i18n/locales`. English is the source and the fallback, and so far the only language. The server and the CLI are English only. Texts of the server are matched to catalog messages by their error code.

In code:

- Components use `useT()`, other code uses `t()` when the text is made. Never call `t()` at module level, because the text would not follow a change of the language; constants hold a `PlainMessageKey` instead.
- Sentences with elements inside use `<Trans>`. Never join a sentence from translated pieces.
- Counts use plural messages such as `{ one: '{count} file', other: '{count} files' }`.
- ESLint refuses text written directly into components.

To add a language:

1. Copy `locales/en` to `locales/<tag>`, for example `locales/pl`, and type the export of its `index.ts` as `Messages`. A missing message does not compile. Keep every `{placeholder}`, and give plural messages all forms of the language (`one`, `few`, `many`, `other`).
2. Add it to `web/src/i18n/registry.ts`: `pl: { name: 'Polski', load: () => import('./locales/pl').then(({ pl }) => pl) }`.
3. Run `make lint test-web`. The tests check placeholders and plural forms of every registered language.

The language picker appears once there are two languages. Without a choice, the browser's language decides. Dates and numbers follow the language of the interface, in the regional variant of the browser. The text shown when JavaScript is off or the browser is too old, and the app manifest, stay English.

## Versioning

Semantic versioning with tags `vMAJOR.MINOR.PATCH`. The server, web application and CLI share one version. The API path, database schema and encryption protocol have their own numbers.

- **Patch:** fixes, no schema change.
- **Minor:** features; may contain an automatic migration.
- **Major:** needs action by the operator, or breaks API or CLI compatibility.

Users may skip versions when upgrading, so all migrations stay in the binary. Downgrades are never supported.

## Release checklist

1. **Gate:** an independent, qualified human has reviewed the encryption protocol and its implementations. Without this, no release may be called production-ready.
2. CI is green on the commit; `make lint test vectors` passes.
3. Base images, Go, npm packages and actions are current: `npm audit`, `govulncheck`.
4. An upgrade from the previous release with real data works, and so does the documented rollback.
5. Backup and restore work as documented, with the binary and with Docker.
6. The web application works on desktop and mobile in current Firefox, Chrome and Safari.
7. The changelog names schema, configuration and protocol changes; documentation matches the code.
8. A licence and a security contact are published.
9. Tag the commit, then run `make release` in a clean checkout and compare `SHA256SUMS` with a second build elsewhere.
10. Install from the archives on amd64 and arm64 before publishing them.

CI builds and tests only; it publishes nothing.
