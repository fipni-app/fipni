# Roadmap

Fipni is an early preview. This page is the public plan: what is done, what comes next, and the
steps after that, toward 1.0. Dates can move. What Fipni can do so far, and what changed, is in
[CHANGELOG.md](CHANGELOG.md).

## Done

### v0.1.0: easier install and desktop comfort (2026-12-24)

- **Ready-made programs** for Linux, Macs and Windows, and one line that downloads, checks and
  unpacks the right one. [Installing Fipni](docs/install.md) goes from nothing to an agent that saved
  its first page.
- **A container image:** [In Docker or Podman](docs/docker.md).
- **`fipni service`:** Fipni starts with the computer, under a user of its own:
  [the guide](docs/own-user.md).
- **`fipni connect`:** one command that connects an agent: [the guide](docs/connect.md).
- **An icon for the desktop,** on Linux and Windows: [the guide](docs/tray.md).

### Before that (2026-12-21)

- **The web page:** a new look with a folder list and a light or dark theme, search by words, a
  login with a name and password, and Log out.
- **Settings in the browser,** with Backup now and a download of the latest backup.
- **The Health page:** a one-click **Dismiss** button for warnings, **Unpause** for paused agents, and
  quieter tidy-up defaults, so that it is less noisy on a new wiki.

## After v0.1.0 (toward v1.0)

- **First: an easy installer for Windows,** a file that you download and double-click. Today it takes two
  PowerShell windows, and commands that you copy from one to the other. A test by hand on an ordinary PC
  showed that it works, and that it is too hard for most people.
- The icon on a Mac too, in its menu bar.
- Opt-in browser editing, off by default. Until then the web page shows pages and does not change
  them.
- Opt-in batch approvals, off by default.
