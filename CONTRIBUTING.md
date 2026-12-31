# Contributing to Pavilion

Thank you for helping. Bug reports, documentation fixes and code are all welcome.

| I want to | Go to |
| --- | --- |
| Report a security problem | [Security](SECURITY.md), never a public issue |
| Get help with my server | [Troubleshooting](docs/troubleshooting.md), then [Discussions](docs/discussions.md) |
| Ask a question or talk about an idea | [Discussions](docs/discussions.md) |
| Report a bug or request a specific feature | [Issues](#issues) |
| Change the code | [Pull requests](#pull-requests) |
| Set up the project and find my way around | [Development guide](docs/development.md) |

## Issues

Search the [existing issues](https://github.com/papernote/pavilion/issues) first.

For a bug, include:

* The version, shown in **Administration**, then **Status**, or by `pavilion version`
* The steps that show the problem
* What you expected and what happened instead
* Your browser or operating system, and the log lines if you run the server

Never post your password, recovery key, setup token or API token.

For a feature, describe the problem you want to solve, not only the solution.

## Pull requests

Open an issue before you start on a large change, a new dependency, or anything that touches encryption, sign in or the database. Small fixes can go straight to a pull request.

1. Fork the repository and create a branch from `develop`.
2. Follow the [development guide](docs/development.md) to run Pavilion.
3. Make one change per pull request and leave unrelated code alone.
4. Add a test for new behavior and for fixed bugs.
5. Update the pages in `docs` if users will notice the change.
6. Run the checks.

   ```bash
   make lint
   make test
   ```

7. Open the pull request against `develop`. Say what changed, why, and how you tested it. Add screenshots for changes to the interface.

Start commit messages with a verb and keep the first line short, for example `Add folder sizes`.

You are responsible for everything you submit, whatever tools you used to write it. Be ready to explain it in review.

## License

By contributing, you agree that your work is licensed under [AGPL-3.0](LICENSE). The logo and other visual assets have [their own terms](LICENCE-ASSETS).
