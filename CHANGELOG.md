# Changelog

All notable changes to Fipni are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

<!-- until the first release -->
This will be v0.1.0, the first release. Nothing is released yet: until then you
[build Fipni from its source](docs/install.md#from-the-source).

### Added

What Fipni can do:

- **Pages** in plain Markdown files, in folders and with tags, with every earlier version, a trash, search, an
  automatic index, templates, sources for facts, and links that survive a move:
  [Trustworthy knowledge](docs/knowledge.md).
- **For agents:** MCP and a [REST API](docs/api.md), a key for each agent with rights of its own, a summary at the
  start of each session, a shared to-do list with handoffs, rule packs, and logs of decisions and mistakes:
  [Agents working together](docs/working-together.md).
- **You decide:** a change to another agent's page waits for your `fipni approve`, except an edit in a folder that you
  shared with that agent. A kill switch stops every agent, a brake pauses one that changes too much at once, and
  `fipni undo` puts back what an agent did: [Keeping agents in check](docs/safety.md).
- **Secrets** are kept locked, apart from the pages. A page that looks like it holds one is refused, and `fipni redact`
  takes one out of a page's earlier versions: [Secrets](docs/secrets.md).
- **Backups** that Fipni makes and checks by itself, with restore and export: [Backups](docs/backups.md).
- **A web page for you,** to read and search the pages, see how Fipni is, and change its settings. You log in with a
  name and password or with a one-time link: [The web page](docs/web.md).
- **A tidy-up check** that lists orphan pages, near copies, old sources, facts written twice and more. It changes
  nothing: [The tidy-up check](docs/tidy.md).
- **An AI helper,** off unless you turn it on, that finds pages by meaning: [The AI helper](docs/ai.md).
- **Setting up:** `fipni setup`, a wizard that an agent goes through with you in a chat ([guide](docs/setup.md)), and
  `fipni connect`, one command that connects an agent and prints what to paste into Claude Code, Codex, Grok Build or
  OpenCode ([guide](docs/connect.md)).
- **Agents on other computers** connect encrypted, at one private address or at every private one that the computer has
  ([guide](docs/network.md)), or through Nginx, Caddy or Tailscale Serve ([guide](docs/reverse-proxy.md)).
- **Ready-made programs** for Linux (Intel/AMD and ARM), Macs (Apple silicon and Intel) and Windows (Intel/AMD), and one
  line that downloads, checks and unpacks the right one. They are not signed: [Installing Fipni](docs/install.md). There
  is a container image too: [In Docker or Podman](docs/docker.md).
- **`fipni service`** has Fipni start with the computer, under a user of its own, so that approvals are real. It works
  on Linux with systemd, on Macs and on Windows. On an ordinary Windows PC one person has tried it, with Windows 11
  Home, and not yet with `--just-me`: [Running Fipni under its own user](docs/own-user.md).
- **An icon for your desktop,** `fipni-tray`, on Linux and Windows: it shows whether Fipni runs, opens the web page, and
  turns Fipni on and off: [The icon](docs/tray.md).
- Fipni and its guides speak **English and Spanish**.

### Changed

For those who built Fipni from its source before, from 2026-12-20 on:

- **To upgrade,** make a backup and keep your old program first ([Upgrading](docs/own-user.md#upgrading)). The older
  Fipni cannot open the upgraded database, but a copy from before stays next to it. `sudo ./fipni service install`
  also upgrades an install that you made by hand with the guide.
- **Fipni does not start** when `config.json` has more than 36500 in `todo_stale_days`, an address with a mistake in it,
  such as `192.168.1.300`, in `network_names`, or a range of every address in `trusted_proxies`. Its message says what
  to change.
- MCP refuses every request with an `Origin` header (`403`), which browsers add. Agents do not send it.
- The certificate you have stays. Only if the Mac's own `python3` or `openssl` has to connect,
  [make a new one](docs/network.md#on-a-mac).
- The web page is no longer only for reading: you can change settings there, after typing your password for those that
  matter. A login lasts 30 days instead of 12 hours, and you can end each one.

### Fixed

These no longer happen:

- "database is locked" on a slow disk, when a command and the server were saving at the same time.
- A page file that an editor saved with Windows' line endings lost its tags and sources when you accepted it.
- One page that the AI helper's model refused held up all the others.
- A one-time login link was used up when a chat program only looked at it.

### Security

- `fipni redact` takes out tags too. It left them alone before: if a tag ever held a secret, run it on that page again.
- `fipni revoke` also cancels the agent's requests that still wait for you.
- The limit on wrong invite codes also holds for tries that come at the same moment.
- On Windows, a new key file can be opened only by you, the administrators and Windows itself. For a file from before,
  `fipni connect` says when others can open it, and how to close it.
- The warning `approvals are not protected` comes in more cases, on Windows too: when another ordinary user owns Fipni's
  program, or can change a folder above it.

[Unreleased]: https://github.com/fipni-app/fipni/commits/main
