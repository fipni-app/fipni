<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="logo/wordmark-dark.svg">
    <img src="logo/wordmark-light.svg" alt="Fipni" height="64">
  </picture>
</h1>

**Quick links:** [Install](docs/install.md) · [Quick start](#quick-start-60-seconds) · [Connect an agent](docs/connect.md) · [Docker](docs/docker.md) · [All guides](#documentation) · [Changelog](CHANGELOG.md) · [Roadmap](ROADMAP.md)

**Self-hosted shared memory, wiki, and safety layer for AI agents.**

[![Linux CI](https://github.com/fipni-app/fipni/actions/workflows/linux.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/linux.yml)
[![macOS CI](https://github.com/fipni-app/fipni/actions/workflows/macos.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/macos.yml)
[![Windows CI](https://github.com/fipni-app/fipni/actions/workflows/windows.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/windows.yml)
[![Docker CI](https://github.com/fipni-app/fipni/actions/workflows/docker.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/docker.yml)
[![Release](https://img.shields.io/github/v/release/fipni-app/fipni)](https://github.com/fipni-app/fipni/releases/latest)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-blue.svg)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-00ADD8.svg)](https://go.dev/dl/)

</div>

**English** | [Español](docs/es/README.md)

![Fipni's web page, with a folder list on the left and a sample guide open on the right.](docs/images/fipni-web.png)

> **Early preview.** Fipni is young and still changes often. Its tests pass on Linux, macOS (Apple silicon) and Windows. Linux and Windows run again at every push to `main` that changes more than the guides; the Mac runs once a week, by hand, and for a version's tag.

## Why Fipni?

Fipni is a self-hosted second brain, wiki, and guide for AI agents: an agent reads it before working and writes back what it learns.

Pages, keys, and safety rules stay on your computer. Agents connect over MCP or a REST API, each with its own key, on this computer or, encrypted, from others.

- **Pages you can trust.** Plain Markdown pages with revision history, trash, tags, search, an automatic index, links that survive moves, sources, templates, and automatic backups.
- **Built for teams of agents.** MCP and a REST API, per-agent keys and rights, a session-start briefing (current work, rules, inbox, and what changed), a shared to-do list and handoffs, rule packs, and decisions and mistakes logs shown to every agent at its start.
- **Safety first.** Changing another agent's page waits for a person's approval, except edits in folders you shared with that agent. There is an emergency kill switch, an automatic rate brake, and undo.
- **Locked secrets vault.** Passwords and tokens stay apart from pages (`fipni secrets`, `fipni run --secret`). A write-time scanner refuses secrets in pages, and `fipni redact` takes one out of a page's history. Backups never hold the key that unlocks secrets.
- **Knowledge hygiene.** A read-only tidy-up check and health page list orphan pages, near copies, stale to-dos, old sources, missing quotes, facts written twice, and lines on many pages, and change nothing. People get a web page to read it on. Optional local AI semantic search is off by default.

## Quick Start (60 seconds)

The commands below are for the bash shell.

Needs `git` and Go 1.26 or newer. Get the newest release from <https://go.dev/dl/>: the Go that a Linux distribution packages is often older. An older Go may still build Fipni without a word: it downloads Go 1.26.0, the oldest that will do, and builds with that, without the security fixes made since. After building, `go version fipni` shows the Go that was really used. **The ready-made programs** need neither: [below](#without-building-it).

Get the code, build Fipni and start it:

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
./fipni serve --data ./data
```

It keeps everything it knows in the `data` folder there.

In a second terminal, from the same folder, make a key for yourself and save a page. Paste the code from the first command when the second asks for it:

```bash
./fipni invite --data ./data me
./fipni join --url http://127.0.0.1:8765 --save ./data/me.key
curl -H @<(printf 'Authorization: Bearer %s' "$(cat data/me.key)") \
  -d '{"path":"notes/first","title":"First note","content":"Hello"}' \
  http://127.0.0.1:8765/api/v1/pages
```

That last form (in the bash shell) keeps the key off the command line and the screen. The reply shows the saved page at `"revision":1`.

**To connect an agent**, such as Claude Code, Codex, Grok Build or OpenCode: `./fipni invite --data ./data my-agent` makes an invite code and prints the `fipni connect` command that uses it. That command saves the key, tries it, and prints what to paste into the agent's program. It changes no other program's settings. Fipni must be running for that. [The guide](docs/connect.md) has the rest, also for an agent on another computer.

**To stop Fipni**, press Ctrl+C in the first terminal.

**To keep it running**, on Linux or a Mac: `sudo ./fipni service install` gives Fipni a user of its own and starts it with the computer, with a new, empty wiki. [Running Fipni under its own user](docs/own-user.md) explains it, and has a simpler way without `sudo`. [On Windows](docs/own-user.md#on-windows) it is `.\fipni.exe service install`, in a window opened as the administrator.

### Without building it

On Linux or a Mac:

```bash
curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex
```

It downloads Fipni, checks it, and unpacks it into a new folder. It installs nothing: it shows the command that does, for you to type. [Installing Fipni](docs/install.md) has the rest, also how to download and check it by hand.

## Documentation

### Getting started

- [Installing Fipni](docs/install.md): from nothing to an agent that saved its first page, in five steps, with the ready-made programs; what their checksums show, and what to do when a Mac or Windows stops them
- [Setting up by chatting](docs/setup.md): the setup wizard, `fipni setup`, which an agent runs with you in a chat (backups, other computers and more; never the safety settings)
- [Backups, restore and export](docs/backups.md)
- [Connect an agent (MCP)](docs/connect.md): one command, `fipni connect`, with a text to paste for Claude Code, Codex, Grok Build and OpenCode
- [Agents on other computers](docs/network.md)
- [In Docker or Podman](docs/docker.md): Fipni in a container, reached only encrypted, and who can approve there
- [Behind a reverse proxy](docs/reverse-proxy.md): Nginx, Caddy or Tailscale Serve in front of Fipni
- [Running Fipni under its own user](docs/own-user.md): install it as a service (`fipni service`), which starts with the computer; needed for approvals to mean anything when agents can run commands on Fipni's computer
- [The icon in the corner of the screen](docs/tray.md): `fipni-tray`, for Linux and Windows: shows whether Fipni runs, opens the web page, and turns Fipni on and off
- [The web page](docs/web.md): a page for people, to read the pages and change the settings; log in with a name and password (`fipni web password`) or a one-time link (`fipni web`)

### Agents, safety & secrets

- [Agents working together](docs/working-together.md): the session start summary, handoffs and the shared to-do list (`fipni todos`), and rule packs (`fipni rules`)
- [Trustworthy knowledge](docs/knowledge.md): links between pages and moving a page without breaking them (`fipni links`), sources, templates (`fipni templates`), the decisions log and the mistakes list
- [Keeping agents in check](docs/safety.md): approvals, folders shared between agents (`fipni share`), the kill switch, the brake, undo, and rule packs (`fipni rules`: written advice for agents, which only you change, though agents may propose some for your `fipni approve`)
- [Secrets](docs/secrets.md): passwords and tokens kept locked (`fipni secrets`, `fipni run --secret`; backups never hold the key that unlocks them, so a restore needs your recovery key and `fipni secrets recover`); rights on each agent's key, never more than its inviter's; the scanner that refuses secrets in pages; `fipni redact` to take one out of a page's history
- [The AI helper](docs/ai.md): optional, off unless you turn it on; finds pages by meaning, and says what page text it sends where

### Reference & troubleshooting

- [The tidy-up check](docs/tidy.md): orphan pages, near copies, stale to-dos, old sources, missing quotes, facts written twice and lines on many pages, on the health page, with `fipni tidy` and for agents; it only reports; `fipni tidy dismiss` hides a warning that is fine
- [REST API](docs/api.md), and [a short guide for agents](docs/rest-guide.md) that also works as a skill
- [Glossary](docs/glossary.md): what each word means in Fipni
- [What to do when `fipni check` finds a problem](docs/problems.md)
- [Changelog](CHANGELOG.md)
- [Roadmap](ROADMAP.md)

## Configuration

Optional file `config.json` in the data folder. The setup wizard fills in most of it ([setup.md](docs/setup.md)); `fipni setup show` lists every setting, and the web page's [Settings](docs/web.md#settings) changes most of them. These are the defaults:

```json
{"listen": "127.0.0.1:8765", "network_listen": "", "network_names": [], "depth_warning": 10,
 "backup_every": "24h", "backup_keep": 14, "backup_dir": "", "source_max_age_days": 180,
 "todo_stale_days": 30,
 "approval_for": "others_pages", "agents_may_stop": true, "brake_window": "10m", "brake_changes": 60,
 "ai_url": "", "ai_model": "", "trusted_proxies": []}
```

`listen` is not encrypted, so it must be `127.0.0.1` or `[::1]`. For other computers use `network_listen` ([guide](docs/network.md)): one private address, or `0.0.0.0:8766` for [any IP](docs/network.md#any-ip).
`trusted_proxies` holds the address of a reverse proxy in front of Fipni ([guide](docs/reverse-proxy.md)). Only a person sets it.
`source_max_age_days` is when a page's source counts as old on the [health page](docs/web.md): that many days after the day it was last checked.
`todo_stale_days` is when an unfinished to-do (open, or taken by an agent) counts as stale in the [tidy-up check](docs/tidy.md): that many days after its last change.

**Safety settings.** Only a person changes them, on the Settings page (which asks for the web password) or by editing this file; agents cannot. Fipni reads the file when it starts, and refuses to start if a setting is mistyped. They only protect anything when agents cannot act as Fipni's user: see [own-user.md](docs/own-user.md).

| Setting | Default | What it does |
|---|---|---|
| `approval_for` | `"others_pages"` | Which agent changes wait for your approval: changes to pages another agent owns, except edits in folders you [shared](docs/safety.md#sharing-a-folder-between-agents) with it; `"all_changes"`; or `"nothing"` (not recommended) |
| `agents_may_stop` | `true` | An agent may pull the kill switch. Only you can release it |
| `brake_window`, `brake_changes` | `"10m"`, `60` | An agent may make at most 60 changes in 10 minutes; the next one pauses that agent until you run `fipni resume --agent NAME` or press **Unpause** on the health page. Only changes that happened count as changes. Refused requests have a count of their own, with the same numbers: the 60th in 10 minutes pauses the agent too. `"off"` turns both counts off |

**The AI helper** ([ai.md](docs/ai.md)) is off unless you set `ai_url`, and only you turn it on, in the same two ways. When it is on, page text and search words go to the model server at `ai_url`, such as `"http://127.0.0.1:1234"` for LM Studio on this computer (Fipni adds the path itself); `ai_model` is the embedding model's name as that server lists it. Emptying `ai_url` turns it off again. `fipni serve` says at start whether it is on, and where it sends. Read [ai.md](docs/ai.md) before turning it on: it says what is sent, and what changes if the address is not this computer.

## Development & Testing

Want to help? Read [CONTRIBUTING.md](CONTRIBUTING.md) first.

```bash
./scripts/check.sh
```

It checks the formatting, runs `go vet` and `staticcheck` (more common mistakes, and code that does nothing), runs every test, runs the tests again under Go's race detector (it stops a test when two parts of the program use the same data at once without taking turns; on Linux it needs a C compiler, such as gcc), builds Fipni without C code for each system, and last runs `govulncheck`: it fails when Fipni's code calls a function of Go or of a library with a known security hole.

**It needs the internet on every run, not only the first:** Go fetches `staticcheck` and `govulncheck` by version and asks its module server about them each time, even once it has them, and `govulncheck` reads Go's vulnerability database. Their versions are at the top of `check.sh`; nothing needs installing.

The same `check.sh` also runs on GitHub's computers (GitHub Actions; the files are in `.github/workflows/`), on Linux at every push to `main` that changes more than the root Markdown files, the guides and the pictures in `docs/images`, and when started by hand from the Actions tab ("Run workflow"). On a Mac it runs once a week, by hand, and for a version's tag. On Windows, at every such push, only `go vet`, the tests and the service test below run.

`./scripts/docker-test.sh docker` (or `podman`) builds the [container image](docs/docker.md) and uses it for real. It is not part of `check.sh`, because it needs Docker or Podman; GitHub runs it at the same times as the Linux checks.

`./scripts/service-test.sh` installs, upgrades and uninstalls `fipni service` for real. It is **only for a computer that is thrown away afterwards**, and starts only when `FIPNI_THROWAWAY=yes` is set and no part of Fipni is there yet; GitHub runs it on Linux at the same times as the Linux checks, `service-test-windows.ps1` on Windows at every such push, and `service-test-mac.sh` on a Mac when the Mac checks run.

`./scripts/release.sh v0.0.0-trial FOLDER` builds the files of a release from the last commit, and publishes nothing. GitHub does that at every such push too, and installs them with the real scripts on Linux, a Mac and Windows, up to a first saved page (`install-test.sh` and `install-test.ps1`, also **only for a computer that is thrown away afterwards**). Only when a version's tag is pushed, and every check has passed, are they published ([release.yml](https://github.com/fipni-app/fipni/blob/main/.github/workflows/release.yml)).

<details>
<summary>More testing & contributor commands</summary>

The write scanner and the redaction also have fuzz tests: Go makes up inputs and checks what must always hold, such as "after a redaction the scanner finds nothing". `check.sh` runs only their starting inputs; a longer run is by hand, one at a time (an input that fails is saved under `internal/core/testdata/fuzz/`):

```bash
go test -run '^$' -fuzz '^FuzzScrub$' -fuzztime 10m ./internal/core/
go test -run '^$' -fuzz '^FuzzFindSecrets$' -fuzztime 10m ./internal/core/
```

The whole-program tests in `test/` build Fipni, start it and talk to it. They can run with the optional AI helper three ways, chosen by `FIPNI_TEST_AI`: `off` (the default, what `check.sh` runs), `fake` (on, with a fake model server inside the tests) and `unreachable` (on, at an address where nothing answers, as when the model server is closed). They must pass the same in all three: that is how we know turning the helper on or off changes nothing else.

```bash
FIPNI_TEST_AI=fake go test -count=1 ./test/
FIPNI_TEST_AI=unreachable go test -count=1 ./test/
```

Tests against a real model server are skipped unless you name one, with `FIPNI_REAL_AI_URL=http://127.0.0.1:1234` and `FIPNI_REAL_AI_MODEL=MODEL` before `go test -count=1 -run 'TestRealServer|TestRealModelSearch' ./internal/ai/ ./test/`. They send only made-up texts.

After adding or upgrading a library, run `./scripts/notices.sh` and read the changes to `NOTICES`.

</details>

## Security note

Approvals use the `fipni approve` command. **For that, and secrets, to be real protection, Fipni must run under its own user** ([own-user.md](docs/own-user.md)). An agent that has that user's access, or administrator rights on the machine, could approve itself and read every secret.

Found a security hole? Please do not open a public issue: [SECURITY.md](SECURITY.md) says how to report it privately.

Fipni is made with **Claude Code**, **Grok Bot** and **Grok Build**, with outside code reviews by **Codex** and **Google Antigravity**, guided and tested in daily use by its maintainer. The repository's automated test and security checks (`./scripts/check.sh`) back that work.

## License

The GNU Affero General Public License, version 3 or (at your option) any later version (AGPL-3.0-or-later). See [LICENSE](LICENSE), and [NOTICES](NOTICES) for the code by others that a built Fipni contains.

In short: you may use, study, change and share Fipni. If you give someone a copy, changed or not, or let people use a changed copy over a network, they must be able to get its source code under the same license. This short version is not legal advice; LICENSE is what counts.
