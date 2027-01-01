## What this changes

<!-- One or two sentences. Link the issue: Fixes # -->

## Checklist

- [ ] This pull request does one thing, and it links the issue.
- [ ] I built Fipni from this branch and tried the change on my own computer.
- [ ] A test comes with the change.
- [ ] Tests pass (`./scripts/check.sh` on Linux or a Mac; on Windows, `go vet ./...` and `go test -count=1 -p 4 -timeout 20m ./...`).
- [ ] The web page still loads nothing from the internet.
- [ ] User-facing text is in both `internal/i18n/messages/en.json` and `es.json`, or I said I need help with Spanish.
- [ ] No real names, host names, keys, passwords, or secret values are in the diff.
- [ ] I understand this contribution is licensed under AGPL-3.0-or-later, with no CLA.
