# Security

Please report security problems privately, not in a public issue.

1. Open the [Security tab](https://github.com/papernote/pavilion/security) of the repository.
2. Choose **Report a vulnerability**.
3. Describe the problem, the version and the steps that show it.

Only the latest release gets security fixes.

## Quantum computers

The keys stored for devices and for shares between users are wrapped with P-256 and ML-KEM-1024 together, so opening them requires breaking both; passkeys and the proof of who sent a key are not protected against quantum computers.

## What encryption does not cover

* **The web app comes from the server.** A hacked or malicious server can send changed code that steals your password. Use a server that you or someone you trust runs.
* **Old versions.** A malicious server can bring back an older version of a file or folder, or move it, without you noticing.
* **Shares that take new files.** The server says which files are in a shared folder. If you share a folder together with files added later, a malicious server can claim that another file is in it and so make Pavilion share that file too. Shares without this option are not affected.
* **Who shares with you.** The names of senders come from the server, and Pavilion does not remember their keys. Compare the codes each time it matters.