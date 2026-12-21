# Contributing to Fipni

Thank you for wanting to help. Fipni is an early preview, looked after in spare time. For
anything bigger than a small fix, please open an issue first, so we can agree on it before
you spend time on the code.

A security hole is the exception: never in a public issue. See [SECURITY.md](SECURITY.md).

## Build and check

Building needs Go 1.26 or newer ([README.md](README.md), "Quick Start (60 seconds)"):

```bash
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
```

Before you open a pull request, run the full check and make sure it ends with
`All checks passed.`:

```bash
./scripts/check.sh
```

It checks formatting, runs `go vet`, `staticcheck` and every test (once more under the race
detector), builds for each system and runs `govulncheck`. It needs the internet ([README.md](README.md),
"Development & Testing").

## How changes are made

- **One change per commit.** The message says why, not only what. Every commit builds and
  passes the check on its own.
- **A test with every change.** A feature or a fix is not done without one. A safety rule also
  needs a test showing that the forbidden action **fails**: a wrong key, no approval, the kill
  switch on.
- **One place for permissions.** REST and MCP both call the same code in `internal/core`.
  Permission and approval checks live only there, so one way in is never weaker than the other.
- **English and Spanish.** Text shown to people goes through `internal/i18n/messages/en.json`
  and `es.json`: add every new message to both. Each doc in `docs/` except `docs/licenses.md`
  (a record of the build, kept in English) has a Spanish copy in `docs/es/` with the same
  headings and commands (`test/docs_test.go` checks this). If you
  cannot write Spanish, say so in the pull request and we will help.
- **The database** changes only through a new numbered migration in
  `internal/store/migrations/`, so stored data survives upgrades.
- **Libraries.** Prefer Go's standard library. Ask in an issue before adding a library: what it
  is for, its license, and what we would write without it. It must build with `CGO_ENABLED=0`
  and work offline. After adding or upgrading one, run `./scripts/notices.sh`.
- **Nothing goes online by itself.** No network calls except those the user turned on, no
  telemetry, and the web page loads nothing from the internet.
- **Nothing real** in code, tests, docs or commits: no real names, host names, IP addresses,
  email addresses, keys or passwords. Tests use made-up values; for addresses, use the ranges
  kept for examples (`192.0.2.x`, `198.51.100.x`, `203.0.113.x`). Never log keys, invite codes or
  secret values.

## License of your contribution

Fipni is licensed under the GNU Affero General Public License, version 3 or (at your option)
any later version ([LICENSE](LICENSE)). By sending a contribution, you agree that it is licensed
under the same terms. There is no contributor license agreement: you keep the copyright of what
you wrote. Only send work that you have the right to share.
