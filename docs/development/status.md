# Status

All twelve phases are built. Automated tests pass, and the findings of several AI reviews were fixed. The fixes of the last round were checked by their authors' tests, not by another review.

| Phase | State |
|---|---|
| 1 Architecture and specifications | done; protocol waits for a human review |
| 2 Backend foundation | done |
| 3 Authentication | done |
| 4 Encryption | done; Go and TypeScript open each other's data |
| 5 Design system | done |
| 6 File manager | done |
| 7 Uploads and previews | done |
| 8 Sharing and account security | done |
| 9 Administration and external API | done |
| 10 CLI | done |
| 11 PWA and mobile | done, but tested in desktop Chromium only |
| 12 Production readiness | done except for the points below |

## Open before a release

- **Release gate:** independent human review of `protocol/encryption`.
- A run of the whole workflow with the real browser and the real CLI in one go: upload in the browser, download in the CLI and the reverse, share, switch the external API off. The parts are tested separately.
- Tests on Firefox, Safari, Android, iOS, Windows and macOS, with physical passkeys and a screen reader.
- CI has never run on GitHub, the arm64 image has never been started, and the systemd unit was only checked statically.
- No upgrade between two versions was tested, because there is only one schema version.
- A license and a security contact.

## Known limitations

- A hostile server can replace the web application's code; see the [threat model](../security/threat-model.md).
- Shares are read-only and hold a fixed set of files and folders; items added to a shared folder later are not included.
- Replacing a file and `pavilion sync` need free quota for the old version, which goes to the trash.
- `pavilion upload --overwrite` does not keep the old version.
- A file that a program changes during its upload, without changing its size and date, can be stored as a mix of both versions.
- Two computers that add the same new name at once create duplicates; sync skips both with a notice.
- Unreferenced objects are reported only by `pavilion-server check` and the log.
- One CLI test process once ended with a panic under heavy load. Its log was lost, and it did not happen again.
