# Development

This page is for people who change the code of Pavilion. Read [Contributing](../CONTRIBUTING.md) before you open a pull request.

| I want to | Go to |
| --- | --- |
| Run Pavilion from source | [Set up](#set-up) |
| See changes to the web app right away | [Work on the web app](#work-on-the-web-app) |
| Find the code for something | [Find your way around](#find-your-way-around) |
| Understand how the parts fit together | [How it works](#how-it-works) |
| Run tests and checks | [Test and check](#test-and-check) |
| Add an endpoint | [Add an API endpoint](#add-an-api-endpoint) |
| Change the database | [Change the database](#change-the-database) |
| Change text or add a language | [Change text or add a language](#change-text-or-add-a-language) |
| Change colors or components | [Change the interface](#change-the-interface) |
| Change encryption | [Change encryption](#change-encryption) |
| Build an image or release files | [Build](#build) |
| Fix a setup problem | [Common problems](#common-problems) |

## Set up

You need:

* [Go](https://go.dev/dl/), the version in [go.mod](../go.mod) or newer
* [Bun](https://bun.sh), the version in [web/package.json](../web/package.json)
* Make and Git
* A C compiler such as GCC, because the Go tests use the race detector

Build everything, create a test certificate and start the server. Run these in the root of the repository.

```bash
git clone https://github.com/papernote/pavilion.git
cd pavilion
git switch develop
make
export PAVILION_TLS_CERT=./data/tls/cert.pem PAVILION_TLS_KEY=./data/tls/key.pem
bin/pavilion-server cert
bin/pavilion-server
```

Open <https://localhost:8443>, accept the certificate warning and create an account with the setup token from the terminal.

Everything is stored in `data`, which Git ignores. To start over, stop the server and delete `data/db`, `data/objects` and `data/uploads`.

All settings are described in [Configuration](configuration.md).

## Work on the web app

Keep the server running and start the development server in a second terminal.

```bash
cd web
bun run dev
```

Open <http://localhost:5173>. Changes to the web app show up right away, and API requests go to `https://localhost:8443`. Set `PAVILION_DEV_SERVER` to use another server.

Some things behave differently here:

* **Passkeys** only work at the server's own address, so test them at <https://localhost:8443> after `make`.
* **The service worker** is only part of a real build. Test installing the app, background uploads and the share menu the same way.

After a change to Go code, run `make server` and start the server again.

## Find your way around

| Folder | What is in it |
| --- | --- |
| `server/cmd/pavilion` | Server program and its maintenance commands |
| `server/internal/api` | Routes, middleware and request handlers |
| `server/internal/auth` | Registration, sign in, sessions, passkeys and recovery |
| `server/internal/files`, `folders`, `uploads` | File tree, trash and incoming files |
| `server/internal/sharing` | Shares with users and public links |
| `server/internal/safes` | Vaults |
| `server/internal/admin` | Server settings, invites, usage and events |
| `server/internal/accounts` | Deletion of whole accounts |
| `server/internal/database`, `storage` | SQLite database and encrypted files on disk |
| `server/migrations` | Database changes |
| `cli/cmd/pavilion` | Command line program |
| `cli/internal/app` | Its commands |
| `cli/internal/syncer` | Folder sync |
| `cli/internal/crypto` | Encryption in Go |
| `web/src/pages` | One component for each page |
| `web/src/features` | Logic and interface of each feature |
| `web/src/components` | Shared components |
| `web/src/services` | API client, sign in and encryption in the browser |
| `web/src/theme` | Colors, fonts and motion |
| `web/src/i18n` | All text of the web app |
| `protocol/file-format` | Test data that both encryption implementations must pass |
| `deployments/docker` | Dockerfile and Compose files |

Vaults are called **safes** in the code.

## How it works

Pavilion has three parts.

| Part | Built with | Job |
| --- | --- | --- |
| Web app | React, TypeScript, MUI | Encrypts and decrypts in the browser |
| Command line | Go | Encrypts and decrypts on the user's computer |
| Server | Go, SQLite | Checks access and stores encrypted data |

The server program contains the built web app, so there is only one file to run.

There are two groups of API routes:

* `/api/v1` is for the web app, which signs in with cookies.
* `/api/v1/external` is for the command line, which uses API tokens. An administrator has to turn it on.

Keep these rules in mind:

* **The server never decrypts.** Names, contents and keys must be encrypted before they are sent.
* **Do not trust the server in clients.** Check what it returns before using it.
* **Never log secrets**, such as passwords, tokens and keys.

[Security](../SECURITY.md#what-encryption-does-not-cover) lists what encryption does not protect.

## Test and check

| Command | What it does |
| --- | --- |
| `make lint` | Checks formatting, types and code style |
| `make test` | Runs all tests |
| `make test-go` | Runs only the Go tests |
| `make test-web` | Runs only the web tests |
| `make vectors` | Checks that Go and TypeScript can read each other's encrypted data |
| `make test-release` | Checks updating, restoring and going back, before a release |

`make test-release` needs Docker. It runs the commands from [Updating](updating.md) and [Backup and restore](backup.md) on test servers of its own, so a mistake in those pages makes it fail. It starts from the latest release. To start from another version, add `OLD_IMAGE=ghcr.io/papernote/pavilion:v1.0.0`.

Run a single test while you work.

```bash
go test ./server/internal/api -run TestName
cd web && bun run test src/theme
```

Tests are next to the code they test, in `_test.go`, `.test.ts` and `.test.tsx` files. Helpers for web tests are in `web/src/test`.

Format Go code with `gofmt -w server cli`.

## Add an API endpoint

1. Put the logic in the matching package in `server/internal`.
2. Add a handler in `server/internal/api`.
3. Register it in the `routes_*.go` file of its area. Choose the middleware for sign in, permissions and rate limits.
4. Add it to the external routes only if the command line needs it.
5. Add a test in `server/internal/api`, including one for a user without access.

## Change the database

Until the first release, edit `server/migrations/0001_init.sql` and start with a new database. After that, add a file with the next number, such as `0002_short_name.sql`. Numbers must have no gaps.

The server applies new migrations when it starts, and backs up an existing database first. Never edit a migration that was released, because servers that already ran it will not run it again.

## Change text or add a language

All text is in `web/src/i18n/locales/en`. Use `useT` or `Trans` to show it. `make lint` reports text written directly in a component.

To add a language:

1. Copy the `en` folder and name it after the [language tag](https://en.wikipedia.org/wiki/IETF_language_tag), such as `de`.
2. Translate the text. Keep the parts in curly brackets, such as `{total}`.
3. Rename the export in its `index.ts` and add the language to `web/src/i18n/registry.ts`.

## Change the interface

* Look in `web/src/components/common` before you build a new component.
* Take colors from `web/src/theme/tokens.ts` instead of writing them in components.
* Import MUI from the component path, such as `@mui/material/Button`.
* Check dark and light theme, a phone-sized window, and use with only the keyboard.

## Change encryption

Open an issue first. A mistake here can expose files or make them unreadable.

The same format is implemented in `cli/internal/crypto` and `web/src/services/crypto`. Change both, then run `make vectors`.

The shared test data is in `protocol/file-format/vectors.json`. If existing values in it change, files that people already stored may no longer open.

## Build

| Command | Result |
| --- | --- |
| `make` | Web app, server and command line in `bin` |
| `make server` | Only the server, with the last built web app |
| `make cli` | Only the command line |
| `make docker` | Docker image named `pavilion` |
| `make release` | Archives and checksums in `bin/release` |
| `make clean` | Deletes `bin` |

Publishing a release on GitHub builds the command line archives and pushes the image to `ghcr.io`.

## Common problems

### "tls_cert and tls_key are required"

The two `PAVILION_TLS_` variables are not set in this terminal. Run the `export` line from [Set up](#set-up) again.

### "file exists" when creating the certificate

You already have a certificate. Skip that command.

### Signing in does not last on the development server

Some browsers, such as Safari, refuse secure cookies over plain HTTP. Start the development server with your test certificate and open <https://localhost:5173>.

```bash
PAVILION_TLS_CERT=../data/tls/cert.pem PAVILION_TLS_KEY=../data/tls/key.pem bun run dev
```

### The server shows an old web app

`make server` does not build the web app. Run `make`, then start the server again.
