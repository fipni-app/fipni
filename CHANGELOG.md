# Changelog

All notable changes to Fipni are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

<!-- until the first release -->
Nothing is released yet. Each day below is when its changes landed on `main`, newest day
first; within a day, in the order they were made.

### 2026-12-23

- On a Mac, the file with the messages of `fipni service` also stays small when a mistake in the service file stops
  Fipni before its server starts, such as a wrong command word. Before, the same message was added every 10 seconds,
  without end.
- In Spanish, every message that sends you to a guide now names the Spanish one (`docs/es/...`). 25 of them named the
  English guide.
- On a Mac, `fipni service install` failed when a program of another user had just stopped using Fipni's address, such
  as a Fipni that you ran yourself: "address already in use", with nothing there. A Mac holds an address for up to half
  a minute for the user who had it. `fipni serve` now goes on trying for 40 seconds there, and says so. On a Mac, an
  address that another program really has is therefore reported as an error only after that time.
- **`fipni service` works on Windows:** in a window opened as the administrator, `.\fipni.exe service install` makes Fipni a
  Windows service with a user of its own, so approvals are real there too. The program goes to `C:\Program Files\Fipni`, and the
  data, the backups and the messages to `C:\ProgramData\Fipni`, a folder that is closed to everyone but Fipni and the administrators.
  `status`, `restart`, `uninstall` and an upgrade work as on Linux. Agents must run under an account that is not an
  administrator's, and the install says so. Not tried yet on an ordinary PC with Windows 10
  or 11. The guide: [Running Fipni under its own user](docs/own-user.md#on-windows).
- **`fipni service install --just-me` works on Windows too:** without the administrator, Fipni becomes a task that starts when you log in,
  and runs as you. So approvals are not protected this way, and the install says so. An upgrade, `status`, `restart` and `uninstall` work as
  on Linux, also in an administrator's window. Not tried yet on an ordinary PC with Windows 10 or 11 either. The guide:
  [As yourself on Windows](docs/own-user.md#as-yourself-on-windows).
- On Windows, `fipni serve` now says so when somebody other than the administrator can change its program, and so approvals are not
  protected. It said nothing before.
- `fipni service` tells you about the Fipni of the whole computer also when your own home folder cannot be found: how it
  is (`status`), and what to type as the administrator. Before, it said only what was wrong with the home folder.
- On Windows, `fipni service ... --just-me` in the administrator's window says what is wrong with your home folder when that cannot
  be found. Before, it said to run it without `sudo`, which Windows does not have.
- On Windows, the installed program finds its data folder whatever the variables of the window say. When it cannot tell, a command stops
  with the reason, and `--data` says which folder you mean. Before, it went on in the folder that `FIPNI_DATA` names, or in your home folder.
- On Windows, `fipni service restart` stops when others can look into Fipni's folder or change its program, and gives the command that puts
  it right. Before, only an install looked at these two.
- On Windows, Fipni's commands in the administrator's window stop at a link in `C:\ProgramData\Fipni`, and say how to delete it. A command
  that runs also keeps the data folder where it is until it has ended.
- On Windows, `fipni service uninstall` stops before it changes anything when others can change the folder where it would write down a
  service or a task that you had changed.
- **`fipni connect` connects an agent with one command.** `fipni invite` now prints it, ready to type, for an agent on Fipni's
  computer and for one on another. It trades the code for a key, tries the key over REST and MCP, and prints what to paste into
  Claude Code, Codex, Grok Build or OpenCode (`--for`), or what any other program needs. It changes no other program's settings and
  never shows the key. For another computer, the command holds the certificate's fingerprint, so `cert.pem` no longer has to be copied:
  `fipni connect` fetches it, and refuses any other before it sends anything. `fipni cert` shows the fingerprint too. `fipni join` stays
  as it was. The guide: [Connecting an agent](docs/connect.md).
- **On Windows, a new key file can be opened only by you, the administrators and Windows itself.** Before, `fipni join` and `fipni connect` left it
  with the rights of its folder, so in a folder outside your own, others who use the computer could read the key. On every
  system, both now warn when others can open the key file, and give the command that closes it.
- Fixes to `fipni connect`: it says that an invite code may have been used when no answer to it came (it said "not used"); it takes
  only Fipni for Fipni, over REST and MCP; it never follows a link to a key or a certificate, and refuses a `fipni-cert.pem` that holds
  more than Fipni's certificate, and a key file that holds more than the key; an empty `--fingerprint` or `--ca` is an
  error; in PowerShell the key no longer stays in the window; and it never shows a key or a code that comes back in an error.
- `fipni invite` puts an IPv6 address in quotes, which zsh needs, and names `localhost` for another computer only when it is all there
  is. `fipni connect` and `fipni join` take every address of this computer itself, such as `127.0.0.2`, without encryption.
- **Ready-made programs, for the first release, v0.1.0.** Nothing is published yet; what will be is built and tried at every push. For Linux
  (Intel/AMD and ARM), Macs (Apple silicon and Intel) and Windows (Intel/AMD): one archive each, with the program, the guides in English and
  Spanish and the licenses, and a list of checksums. One line downloads it, checks it and unpacks it into a new folder
  (`install.sh`, and `install.ps1` for Windows). It installs nothing and asks for no password: it shows the command that does. A download with
  another checksum is deleted. The programs are not signed. The guide: [Getting Fipni](docs/install.md).
- The container image will be published together with a release, as `ghcr.io/fipni-app/fipni`.
- On Windows, a Fipni installed with `--just-me` could crash a moment after it started, or lose a file that it had open, such as its messages.
  Windows then started it again within a minute. The Windows service was not affected.
- **`fipni service stop` turns Fipni off for a while:** until you start it again, or until the computer does (with `--just-me`, until your
  next login). `fipni service status --json` tells another program how Fipni is, and where it takes connections.
  The guide: [Turning it off for a while](docs/own-user.md#turning-it-off-for-a-while).
- **An icon for your desktop, on Linux and Windows:** `fipni-tray`, in the same download, shows whether Fipni runs, has stopped with an error or is off. Its
  menu opens the web page and turns Fipni on and off, and with a tick there it starts when you log in. It holds no key and cannot approve anything. For a Fipni
  under its own user, your system asks for your password each time. The guide: [The icon in the corner of the screen](docs/tray.md).

### 2026-12-22

- Encrypted connections: the certificate that Fipni makes no longer has a "Key Usage" line, because
  the Mac's own `python3` and `openssl` refused it. It still says that it cannot sign other
  certificates. **An install that has a certificate keeps it**: only if you need those two programs,
  make a new one ([docs/network.md](docs/network.md#on-a-mac)).
- GitHub Actions: on macOS, the checks also ask the Mac's own programs whether they trust the
  certificate, and that they still refuse an old one.
- Database: on a slow disk, a command such as `fipni invite`, or the server saving a page, could
  fail with "database is locked" when the other was writing without a pause. Each now tries for
  30 seconds instead of 5.
- MCP behind a reverse proxy: a proxy on Fipni's own computer that passes its own name on, as the web
  login needs, had every MCP request refused (`403`), while REST worked. MCP now works through a proxy
  whose address is in `trusted_proxies`. From anywhere else it is refused as before, whatever the
  request says about itself, and the refusal now says what to do. What a web page sends under such a
  name is refused through a listed proxy too.
- Docs: a guide for [Nginx, Caddy and Tailscale Serve](docs/reverse-proxy.md) in front of Fipni. The
  Nginx lines moved there from the web page's guide, with one more: without it Nginx refuses a long page.
- Any IP: `network_listen` can be `0.0.0.0:8766`, every IPv4 address the computer has, now or later. It
  is off by default, always encrypted, and a choice in `fipni setup`. Fipni hangs up on every connection
  from or to a public internet address before reading a byte. The certificate covers the private addresses
  the computer has when it is made; if one changes later, Fipni starts and says which it does not cover.
  `[::]`, every IPv6 address, is refused. An install that uses one address works as before.
- Setup wizard: question 5 lists this computer's private addresses ready to answer with, each with the
  network connection it is on.
- `fipni cert` lists everything the certificate covers, not only what the settings ask for.
- `network_names` also takes private addresses, for a Fipni in a container, which cannot see its computer's
  own address. Public addresses are refused, and so is an address with a mistake in it, such as
  `192.168.1.300`, which passed for a host name before.
- Docker and Podman: a `Dockerfile`, a `docker-compose.yml` and [a guide](docs/docker.md). The image holds
  Fipni and its licenses and nothing else, for Intel/AMD and ARM. Fipni runs in it as a user of its own
  without the administrator's powers, is reached only encrypted, at first only from the same computer, and keeps
  its data and backups on a volume. GitHub builds and tries it with Docker at every push. There is no ready-made
  image yet.
- MCP refuses every request from a web page (one with an `Origin` header), at every address. Before, only
  those that came to this computer's own address under a reverse proxy's name were refused. Agents do not send
  that header; a program that does now gets `403` with the reason.
- `fipni serve` and `fipni web` no longer give `localhost` as an address for other computers, where it would lead
  to that computer itself, but apart, for this computer. With any IP, they leave out IPv6 addresses, where
  Fipni does not listen, and nothing counts the addresses of a network connection that is turned off.
- From one address to any IP: Fipni now says that the certificate from before does not cover `127.0.0.1` and
  `localhost`.
- Docs: in the proxy guide, Nginx and Caddy answer at one private address, and Nginx writes no access log, as
  a one-time link has its code in the address.
- Docs: in the Docker guide, which settings are on the web page, helper commands that run as Fipni's user,
  rootless Docker, what not to put in `trusted_proxies`, and that the AI helper works only over `http://` there.
- A page with an interrupted move that needs a person now waits for that person at its old path too, as the
  message always said. Before, an edit there went ahead, and the note about the move was lost.
- Web page: a one-time login link is used up only when it is opened (`GET`). A `HEAD` request, as some chat programs
  and proxies send to look at a link, used it up, and the person's own click was refused.
- `fipni redact` takes tags that look like they hold a secret off every saved version, and a page with such a tag
  does not come back from the trash until it is redacted. Before, redaction left tags alone, so one stayed in the
  page's old versions for good.
- `fipni revoke` cancels the agent's requests that still wait for you, and says which. When you approve a request about
  a secret or a rule pack, which carries it out at once, Fipni checks that the agent still has access and the right to
  ask.
- A page file saved by an editor that ends lines the Windows way is still read as that page. Before, `fipni accept`
  took the lines about the page (title, tags, owner) for part of its text, and the page lost its tags and sources.
- Joining: the limit of 10 failed tries a minute for each address also holds for tries that come at the same moment.
  A try that is too long, or not text, counts too.
- The warning `approvals are not protected` at the start also comes when the program file belongs to another ordinary
  user than the one Fipni runs as, or when a folder further up can be changed. It names the file or folder.
- The tidy-up check for agents and on the health page reads Fipni's saved copy of each page, as `fipni tidy` does. Text
  that was put into a page file outside Fipni counts once you accept it. Before, Dismiss could fail on such a page.
- `fipni service`, on Linux with systemd: `sudo ./fipni service install` has Fipni start with the computer, under a
  user of its own, in place of the commands of [docs/own-user.md](docs/own-user.md) that were typed by hand. It puts
  the program where only the administrator can change it, and says that Fipni runs only once Fipni takes connections.
  Run again with a newer program it upgrades; a service file with lines of your own is left as it is. `status`,
  `restart`, which first checks the settings, and `uninstall`, which keeps the data. `--just-me` installs it as
  yourself, without `sudo`, and warns that approvals are not protected then. It is the only command that the
  administrator may run.
- The service file for Linux is now `internal/service/fipni.service`, and gives Fipni 75 seconds to stop: some
  systems give 45, less than a running request may take. An install made by hand keeps its own file.
- Setup wizard: the first question says where the language of a Fipni run as a service is chosen. It named a file
  that has moved.
- `fipni service` works on a Mac too, with `launchd`: the same commands, checks and refusals as on Linux, both with
  a user of its own and with `--just-me`. The program, the data and the messages are in `/Library/Fipni`, which only the
  administrator can change. The commands for a person there begin with `sudo -H -u fipni /Library/Fipni/fipni`;
  [docs/own-user.md](docs/own-user.md#on-a-mac) has the rest. What Fipni tells a person to type is now right for the
  system it is on.
- After `fipni setup apply`, the advice for a Fipni that runs as a service is `fipni service restart`, which checks the
  settings first, and no longer `systemctl restart`.
- GitHub Actions: on macOS, `fipni service` is also installed, upgraded and removed for real.
- `fipni service uninstall` also stops a Fipni whose service file was deleted, and `status` still shows it. Before,
  both said that nothing was installed, while Fipni went on running.
- `fipni service install` refuses a link in the place of `/var/lib/fipni`. To keep the data on another drive, mount the
  drive there ([docs/own-user.md](docs/own-user.md#2-settings)).

### 2026-12-21

- Docs: how to connect OpenCode over MCP or REST, a short rule of thumb for REST versus
  MCP, this changelog, the roadmap, and a note on how Fipni is built.
- Health page: a Dismiss button on each tidy-up warning, for the signed-in person.
- Tidy-up check: quieter defaults, so two sibling starter pages that only share an outline
  are less often listed as near copies or as a fact written twice. The words that differ
  must be each page's topic, so a copy in which a fact was later changed is still listed.
- Web page: a Log out button that ends the browser session, and a read-only search box
  that finds pages by words and, when the AI helper is on, by meaning.
- Web page: a folder list on the left, breadcrumbs, a light or dark theme button that needs
  no scripts, a refreshed look, and a screenshot of it in the README, made from a demo wiki.
- Web page: the footer and the hint from `fipni web` no longer say the page changes nothing,
  since Dismiss, Log out and the theme button each change one thing; they now say that
  viewing shows pages without editing them. The README screenshot is made again to match.
- Web page: fixes from two fresh-eyes reviews. Dismiss, Log out and the theme button now
  work in real browsers: the page asked them to hide where its own forms came from, and every
  click was refused. Search snippets highlight the matching words instead of showing `**`,
  and a failed search by meaning no longer also says nothing is close. A moved page's
  breadcrumbs and folder list show where it is now, and its history and versions keep them.
  The theme button never leads back to a "not allowed" page, a Dismiss of a warning about
  long paths with letters such as `ñ` is no longer refused as too big, and a Menu closed on a
  narrow screen can be opened again after the window is widened. Pages for
  someone not logged in no longer work out breadcrumbs from the address.
- Tidy-up check: sibling starter pages are kept out of the AI helper's near copies too, and
  two pages that share no word, such as two empty pages, are never taken for siblings.
  Dismiss on the health page saves exactly the warning it checked.
- Token meter: counts are added up in memory and saved once a minute and when Fipni stops,
  instead of a write to disk at the end of every request; the web page includes the counts
  not saved yet. A crash or a power cut can lose the last minute's counts.
- Token meter: the web page and the docs say why an agent on MCP can look many times heavier
  than one on REST: the meter also counts MCP's own traffic, such as the list of tools and
  each answer sent twice, which an app need not give its model.
- AI helper: one page the model refuses no longer holds up the others. After a failed batch,
  its pages are sent one at a time; a refused page is named in Fipni's messages and waits
  until its text changes or Fipni restarts.
- `fipni serve` no longer mentions an old shared `token` file from before per-agent keys.
- AI helper: only a model server that turns a page's text down (400, 413 or 422) leaves the
  page out. A page that meets a busy server or another error is tried again later, and the
  error shows on the health page. A page long enough to fill a batch by itself is left out
  too when it is refused, so the older pages behind it are sent. When saving one page
  fails, the pages saved before it still count on the health page.
- Token meter: each backup saves the counts not saved yet first, so it holds them. When
  Fipni stops, the meter is saved after the last running requests finish, and a failure to
  close the data folder is logged.
- Docs: a Spanish typo in the API guide.
- GitHub Actions: the checks run on macOS at every push to `main`, as on Linux, and a new
  Windows workflow runs `go vet` and the tests at the same times.
- Windows: when a folder appears at `fipni join --save` while the code is pasted, the words
  say it is a folder and that the code was not used, as on Linux and macOS. The setup tests
  use full paths that Windows takes.
- Web page: a login page that can be bookmarked, `/web/login`, with a name and password. Set
  them with `fipni web password` on Fipni's computer (the password is typed twice and not
  shown, or sent on one line by a script); only an Argon2id hash is kept, and setting or
  changing it logs every browser out and cancels links not opened yet. A restore clears it, as
  it ends web logins. The one-time link from `fipni web` still works, and is the way back in.
- Web page: five wrong tries in 15 minutes lock logging in for 15 minutes, from that address
  and for that name; the one-time link is never locked. A new setting, `trusted_proxies`
  (empty unless set), lets a reverse proxy pass on the browser's address; from anywhere else
  `X-Forwarded-For` and `X-Real-IP` are ignored.
- Web page: a first-run setup page, `/web/setup`, to choose the name and password once, with
  a one-time link that `fipni serve` shows when it runs in a terminal (as a service it only
  says how to set one) and that `fipni web` shows while no password is set.
- Web page: sessions last 30 days instead of 12 hours, and a "Signed-in devices" page lists
  every browser logged in, with Log out for each and "Log out all devices".
- Health page: the recent tries to log in to the web page, and how each ended: the last 50
  that worked and the last 50 that did not.
- Web page: behind a reverse proxy in `trusted_proxies` that says `X-Forwarded-Proto: https`,
  the cookies are marked `Secure`, and a form must come from the `https` page. From any other
  address that header is ignored.
- Web page: a Settings page, with every setting in plain words, a "Changed from default" mark
  and Reset to default. Changes are saved in `config.json` and count at once, without a restart.
  Those about safety, backups, the AI helper and trusted proxies ask for the web password; the
  addresses and the backup folder are only shown.
- Settings page: change the web page's name and password, with the password there is. Every
  other browser is logged out, as with `fipni web password`.
- Health page: when the kill switch is on, or the runaway brake has paused an agent, it says so,
  since when and by whom, with an Unpause button that asks for the web password.
- Settings page: "Test AI connection" asks the AI helper's model one question and says how long
  it took, or what went wrong.
- Settings page: "Backup now", and "Download ZIP" for the latest backup. Both ask for the web
  password. A backup is checked whole before it is sent.
- Web page: choosing the first password logs out every browser that a link had let in, and it can
  be chosen only once. A browser that is logged out while a change is under way changes nothing.
- Health page: Unpause ends only the pause that the page showed, not one that began since.
- Settings page: after a refusal, the page keeps what you changed and shows everything else as
  it is now, so trying again never puts an older value back.
- `config.json`: a file that holds only `null` can be changed again, one with a setting in it
  twice is left alone until you take one out, and settings that are saved are in use even if the
  disk did not confirm them in time.
- Settings: `todo_stale_days` goes up to 36500, and `trusted_proxies` takes no range of every
  address (`0.0.0.0/0`, `::/0`). **Fipni does not start with a `config.json` outside those limits;
  its message says what to change.**
- Stopping Fipni ends a download or a test of the AI helper at once, and such a stop is no
  longer reported as a failure.

### 2026-12-20

- Initial public preview of Fipni: a single-binary shared memory for AI agents, with REST
  and MCP, backups and restore, key-based access and approvals, an encrypted
  secrets vault, a read-only web and health UI, optional local AI search, tidy-up checks,
  and English and Spanish docs.
