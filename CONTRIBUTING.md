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

**Windows**, in PowerShell, from your fork. Clone with `core.autocrlf=false`: Git's usual Windows setting turns each line ending into two characters, and the tests compare files as they are.

```powershell
git clone -c core.autocrlf=false https://github.com/YOUR-NAME/fipni
cd fipni
$env:CGO_ENABLED = 0
go build -o fipni.exe ./cmd/fipni
.\fipni.exe serve --data .\data
```

Leave that window open. Fipni keeps this test copy in the `data` folder.

In a second terminal, from the same folder, set a password for the web page. On Linux or a Mac:

```bash
./fipni web password --data ./data --user admin
./fipni web --data ./data
```

On Windows, the same with `.\fipni.exe` in place of `./fipni`. The password command asks twice and does not show what you type (at least 10 characters). Then open <http://127.0.0.1:8765/web/login> and log in as `admin`. `fipni web` also prints a one-time link.

To connect an agent as well, `./fipni invite --data ./data my-agent` (on Windows, `.\fipni.exe invite --data .\data my-agent`) makes an invite code for that agent. That code is not a web login.

To stop Fipni, press Ctrl+C in the first window.

On Linux or a Mac, run `./scripts/check.sh` before you open a pull request, and make sure it ends with `All checks passed.` It needs the internet ([README.md](README.md#development--testing)). On Windows, run `go vet ./...` and `go test -count=1 -p 4 -timeout 20m ./...`. GitHub runs the Linux and Windows checks when a change that is more than the guides is pushed to `main`.

## Where to help

**Open to contributors**

- The look of the web UI: templates in `internal/web/templates/`, styles in `internal/web/static/`, and the web screenshots in `docs/images/`. Guides: [docs/web.md](docs/web.md). Login, sessions, and the rest of `internal/web/` stay with the maintainer.
- The Windows installer. Today Windows is installed with the PowerShell script `scripts/install.ps1` and `fipni service install`. A double-click installer is still to come. Guide: [docs/install.md](docs/install.md). That script is fetched and run as-is, so the maintainer reviews every change to it.

**Core**, where changes need the maintainer's review

- The server, keys and auth, secrets, the agent API (REST and MCP), and the CLI.
- Build and release files, GitHub workflows, and the rest of the tree outside the templates, styles, and docs images above.

The maintainer still reviews every pull request, including web UI and installer work. If a web or installer change also needs a core change, say so in the issue and keep that core part as small as you can.

A feature or a fix is not done without a test. The web page loads nothing from the internet: no CDN scripts, styles, or fonts.

Text shown to people goes through `internal/i18n/messages/en.json` and `es.json`: add every new message to both. Each guide in `docs/` except `docs/licenses.md` has a Spanish copy in `docs/es/`. If you cannot write Spanish, say so in the pull request.

Use made-up values in code, tests, docs and commits: no real names, host names, keys or passwords.

## License of your contribution

Fipni is licensed under the GNU Affero General Public License, version 3 or (at your option) any later version, AGPL-3.0-or-later ([LICENSE](LICENSE)). By sending a contribution, you agree that it is licensed under the same terms. There is no contributor license agreement: you keep the copyright of what you wrote. Only send work that you have the right to share.
