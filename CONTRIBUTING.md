# Contributing to LogPasta

Bug reports and pull requests are welcome.

## Reporting a bug

[Open an issue](https://github.com/Zerout/logpasta/issues) with the LogPasta version, how you run it, what you expected to happen, and what happened instead. The log often helps (`docker logs logpasta`), but remove IP addresses and other private data from it first.

Please report security problems [privately](SECURITY.md) instead.

## Changing the code

You need:

- [Go](https://go.dev/doc/install) 1.21 or later, which downloads the exact version LogPasta needs by itself
- A C compiler, such as `gcc`, to build SQLite
- [Node.js](https://nodejs.org/) 24 and [ShellCheck](https://www.shellcheck.net/) to check the frontend code and the shell scripts
- [Docker](https://docs.docker.com/engine/install/) with the Compose plugin for the end-to-end tests

Create a branch from `master`, make your change, and add tests for it. To try it out, start LogPasta on <http://localhost:3001>:

```bash
PORT=3001 go run ./cmd/logpasta
```

Before you open a pull request, run the checks that GitHub will run on it too:

```bash
./dev-scripts/run-go-tests --full
./dev-scripts/check-go-formatting
./dev-scripts/check-bash
./dev-scripts/check-trailing-whitespace
./dev-scripts/check-trailing-newline
```

```bash
npm ci
npm run check-format
npm run lint
```

```bash
./dev-scripts/run-e2e-tests
```

If users will notice your change, describe it under "Unreleased" in the [changelog](CHANGELOG.md). In the pull request, explain what was wrong or missing, and how you tested your change.

Your contribution will be available under the project's [MIT License](LICENSE).
