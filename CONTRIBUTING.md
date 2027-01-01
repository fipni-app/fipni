# Contributing to Fipni

Thank you for wanting to help. Fipni is an early preview, looked after by the maintainer.

A security hole is the exception: never in a public issue. See [SECURITY.md](SECURITY.md).

## How a change lands

1. Fork this repository on GitHub.
2. Make a branch in your fork.
3. Open a pull request to `main` on this repository.

Nothing merges without the maintainer's review.

For anything bigger than a small fix, please open an issue first, so the work can be agreed before you spend time on the code. Keep each pull request small, one thing each, and link the issue.

## Build and run a local test Fipni

You need `git` and Go 1.26 or newer ([README.md](README.md#quick-start-60-seconds)). Use a folder of your own, and made-up pages only. This starts a copy that listens only on this computer; it does not install Fipni as a service.

**Linux or a Mac**, in a terminal, from your fork:

```bash
git clone https://github.com/YOUR-NAME/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
./fipni serve --data ./data
```

**Windows**, in PowerShell, from your fork:

```powershell
git clone https://github.com/YOUR-NAME/fipni
cd fipni
$env:CGO_ENABLED = 0
go build -o fipni.exe ./cmd/fipni
.\fipni.exe serve --data .\data
```

Leave that window open. Fipni keeps this test copy in the `data` folder.

In a second terminal, from the same folder, make a key and a password for the web page. On Linux or a Mac:

```bash
./fipni invite --data ./data me
./fipni web password --data ./data --user admin
./fipni web --data ./data
```

On Windows, the same with `.\fipni.exe` in place of `./fipni`. The password command asks twice and does not show what you type (at least 10 characters). Then open <http://127.0.0.1:8765/web/login> and log in as `admin`. `fipni web` also prints a one-time link.

To stop Fipni, press Ctrl+C in the first window.

On Linux or a Mac, run `./scripts/check.sh` before you open a pull request, and make sure it ends with `All checks passed.` It needs the internet ([README.md](README.md#development--testing)). On Windows, run `go test ./...`. GitHub also runs the checks on the pull request.

## Where to help

**Open to contributors**

- The web UI, in `internal/web/` (templates, styles, and the pages people use in the browser). Guides: [docs/web.md](docs/web.md).
- The Windows installer. Today Windows is installed with the PowerShell script `scripts/install.ps1` and `fipni service install`. A double-click installer is still to come. Guide: [docs/install.md](docs/install.md).

**Core**, where changes need the maintainer's review

- The server, keys and auth, secrets, the agent API (REST and MCP), and the CLI.

The maintainer still reviews every pull request, including web UI and installer work. If a web or installer change also needs a core change, say so in the issue and keep that core part as small as you can.

Text shown to people goes through `internal/i18n/messages/en.json` and `es.json`: add every new message to both. Each guide in `docs/` except `docs/licenses.md` has a Spanish copy in `docs/es/`. If you cannot write Spanish, say so in the pull request.

Use made-up values in code, tests, docs and commits: no real names, host names, keys or passwords.

## License of your contribution

Fipni is licensed under the GNU Affero General Public License, version 3 or (at your option) any later version, AGPL-3.0-or-later ([LICENSE](LICENSE)). By sending a contribution, you agree that it is licensed under the same terms. There is no contributor license agreement: you keep the copyright of what you wrote. Only send work that you have the right to share.
