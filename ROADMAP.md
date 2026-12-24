# Roadmap

Fipni is an early preview. This page is the public plan: what is done, what comes next, and the
steps after that, toward 1.0. Dates can move. What Fipni can do so far, and what changed, is in
[CHANGELOG.md](CHANGELOG.md).

## Done (2026-12-21)

- **The web page:** a new look with a folder list and a light or dark theme, search by words, a
  login with a name and password, and Log out.
- **Settings in the browser,** with Backup now and a download of the latest backup.
- **The Health page:** a one-click **Dismiss** button for warnings, **Unpause** for paused agents, and
  quieter tidy-up defaults, so that it is less noisy on a new wiki.

## Next up: v0.1.0 — Easier install and desktop comfort

<!-- until the first release -->
Nothing is released yet. What is in this list is built, is on `main`, and is tried again at every
push. It comes out with v0.1.0:

- **Ready-made programs** for Linux, Macs and Windows, and one line that downloads, checks and
  unpacks the right one: [Getting Fipni](docs/install.md).
- **A container image:** [In Docker or Podman](docs/docker.md).
- **`fipni service`:** Fipni starts with the computer, under a user of its own:
  [the guide](docs/own-user.md).
- **`fipni connect`:** one command that connects an agent: [the guide](docs/connect.md).
- **An icon for the desktop,** on Linux and Windows: [the guide](docs/tray.md).

Still to do before that:

- One install guide that goes all the way, from nothing to an agent that saved its first page.
- A review of the whole repository with fresh eyes.
- A rehearsal of the release, `v0.1.0-rc.1`, and a test on an ordinary Windows PC.

## After v0.1.0 (toward v1.0)

- The icon on a Mac too, in its menu bar.
- Opt-in browser editing, off by default. Until then the web page shows pages and does not change
  them.
- Opt-in batch approvals, off by default.
