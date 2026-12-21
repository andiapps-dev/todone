# Contributing to ToDone

Thank you for looking. ToDone is a small family to-do app (Go, Postgres, Svelte) kept deliberately simple, so the best
contributions are bug fixes and changes that make something existing work better. For anything bigger, open an issue
first so we can agree it fits before you spend the time.

## Running it

```sh
./setup.sh && docker compose up -d     # a working instance; see docs/SELF-HOSTING.md
```

You need Docker and Go (see `go.mod`). Node is not needed on your machine: `./web.sh` runs it in a container.

## Tests

Everything is run through scripts that start a throwaway Postgres in Docker. Set `DOCKER=docker` if your Docker needs no `sudo`.

```sh
DOCKER=docker ./test.sh ./...           # Go tests
DOCKER=docker ./test-web.sh             # web tests (some drive the real server)
./web.sh npx svelte-check               # types
DOCKER=docker ./coverage.sh             # both, and fails under the floors in coverage.min
DOCKER=docker ./safari.sh               # browser tests in WebKit and Chromium (slow; needs a container image of about 2 GB)
```

The coverage floors only go up. A change that adds code adds tests for it; a bug fix adds a test that fails without
the fix. [docs/TESTING.md](docs/TESTING.md) explains the layers.

## Changes

- Keep a change to one thing. Match the code around it; run `gofmt`.
- Add a line to `CHANGELOG.md` under a new heading, written for people who use the app rather than for developers.
- Commit messages: a short subject (`type(scope): what`) and a body that says *why*.
- The pull request runs the same checks as above in CI; it needs to be green.

## Security

Do not open an issue for a vulnerability; see [SECURITY.md](SECURITY.md).

By contributing you agree your work is released under the [MIT licence](LICENSE).
