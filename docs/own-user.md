# Running Fipni under its own user

Approvals, the kill switch and undo are only real if agents cannot do what a person does.
**An agent that can run commands as the user Fipni runs as can approve its own changes, release
the kill switch, or edit Fipni's data directly.** So on a computer where agents run commands,
Fipni must run as a user of its own, and the person's commands must need a password agents do
not have.

This guide is for **Linux with systemd** (Fedora, Debian, Ubuntu and most others), for **macOS** and for **Windows**.
The commands shown are the ones for Linux; [On a Mac](#on-a-mac) and [On Windows](#on-windows) say what to type there instead. It uses
`sudo`, so it needs the administrator's password. Each step says what success looks like.
Where no agent runs commands, there is a [simpler way](#the-simple-way-as-yourself) without either.

## What protects what

| | Who can do it |
|---|---|
| Read or change Fipni's data, keys and settings | only the `fipni` user (its folder is closed to everyone else) |
| Approve, deny, stop, resume, undo, give one agent's pages to another (`fipni transfer-owner`), share a folder (`fipni share on`, `off`), invite, revoke, redact, every `fipni secrets` command, `fipni run`, and changing rule packs (`fipni rules on`, `off`, `set`, `remove`) | only someone who can become `fipni`: with `sudo` and the password |
| Unpause agents, change settings, make or download a backup and change the web password on the [web page](web.md) | someone logged in there who types the web password again. A few everyday settings, Dismiss and Test AI connection need only the login |
| Unlock secrets | Fipni, with `secrets.key`, which only the `fipni` user can read; or you, with the recovery key you keep elsewhere |
| Replace the Fipni program | only the administrator (it lives in `/usr/local/bin`, on a Mac in `/Library/Fipni`, on Windows in `C:\Program Files\Fipni`) |
| Read pages and propose changes | agents, through their keys, under the rules |

**For this to hold, agents must not have administrator rights:** no `sudo` password, no rule
that lets them use `sudo` without one, and no membership of groups that amount to the same,
such as `docker`. Check with `id` as the user the agents run as. **Nor may they learn the web
password:** with it they could loosen the settings that hold them back. Keep it in a password manager
that asks before it gives a password out, not in a file.

## 1. Install

In the folder of a [ready-made Fipni](install.md) that you unpacked, or in the one with its source. The first line builds it from the source: leave it out
for a ready-made one.

```bash
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
sudo ./fipni service install
```

Success: `Fipni is running. It takes connections at 127.0.0.1:8765.`, and `It starts with the
computer.` The command says each thing it does:

- it makes the user `fipni`, who cannot log in and has no `sudo`, and the folder `/var/lib/fipni`,
  closed to everyone else. Fipni's data will be in `/var/lib/fipni/.fipni`, and its backups in
  `/var/lib/fipni/.fipni-backups`;
- it puts the program at `/usr/local/bin/fipni`, where only the administrator can change it;
- it writes the [service file](../internal/service/fipni.service), which tells the system to start
  Fipni as `fipni` and to let it write nowhere but in its own folder;
- it starts Fipni, and waits until it takes connections.

**It looks first and changes nothing when something is in the way:** another program at Fipni's
address, a user or a folder of that name that is not Fipni's, or settings with a mistake. If Fipni is
started and stops again, it shows Fipni's own last messages. After you put it right, type the same
command again: it goes on from where it was.

Fipni speaks the language of your system. To choose another: `sudo env FIPNI_LANG=es ./fipni service install`.

Any time later:

```bash
/usr/local/bin/fipni service status
```

It says whether Fipni runs and whether it starts by itself. Fipni also starts again by itself if it
stops with an error, for example when the Tailscale address is not up yet. Its messages:
`sudo journalctl -u fipni` (add `-f` to follow). Without `sudo`, some systems, such as Debian,
show you none of them.

**There should be no line `WARNING: approvals are not protected`,** neither in those messages nor from `service install`,
`service status` or `service restart`. If there is, someone other than the administrator can change the program file, or a
folder on the way to it. The line names which one: give that folder back to the administrator.

## 2. Settings

Fipni runs with safe settings already: only this computer reaches it, and it makes a backup every day.
To change them, use the setup wizard ([setup.md](setup.md)), run as `fipni`: an agent can lead
the chat, and you run the commands it gives you:

```bash
sudo -u fipni /usr/local/bin/fipni setup questions
sudo -u fipni /usr/local/bin/fipni setup apply --backup-every 12h
sudo /usr/local/bin/fipni service restart
```

Success: `Saved in /var/lib/fipni/.fipni/config.json`, with each change listed, and after the last
one `Fipni is running`. If every answer is already the default (`--backup-every 24h`, for example) and
there is no `config.json` yet, the second says `Nothing to write` instead, with the next steps. That
is fine: Fipni uses the defaults.

`service restart` reads the settings before it stops anything. With a mistake in them it says so, and
the Fipni that runs goes on. As the administrator it reads them only from an ordinary file: it refuses a
`config.json` that is a link, and a link in place of the data folder that leads out of `/var/lib/fipni`.
`service install` refuses a link in place of `/var/lib/fipni` itself. To keep the data on another drive, mount
the drive there.

**The language** is not in `config.json`. For a Fipni that is installed already, it is the line
`Environment=FIPNI_LANG=en` in its service file: `sudoedit /etc/systemd/system/fipni.service`, make it
`es`, then `sudo systemctl daemon-reload` and `service restart` as above.

Or, if you already have a `config.json` (for example with `network_listen`), copy it in and restart:

```bash
sudo install -o fipni -g fipni -m 0600 config.json /var/lib/fipni/.fipni/config.json
sudo /usr/local/bin/fipni service restart
```

## 3. Moving an existing install

To go on with the pages of a Fipni that you ran in another way, stop that one, then put its whole data
folder in the place of the new, empty one. One at a time:

```bash
sudo systemctl stop fipni
sudo mv /var/lib/fipni/.fipni /var/lib/fipni/.fipni-empty
sudo cp -a OLD-DATA-FOLDER /var/lib/fipni/.fipni
sudo chown -R fipni:fipni /var/lib/fipni/.fipni
sudo mv /var/lib/fipni/.fipni/tls /var/lib/fipni/tls-old
sudo /usr/local/bin/fipni service restart
```

The fifth is for an install that other computers use, and fails harmlessly on any other. It has Fipni
**make a new network certificate**, because agents may have read the old private key: give every
other computer the new `cert.pem`. Delete the old data folder once all is well, so nobody uses it
by mistake.

If the old one was installed [as yourself](#the-simple-way-as-yourself), first run
`~/.local/bin/fipni service uninstall`, before step 1. It keeps the data, in `~/.fipni`.

## 4. The person's commands

Every command that changes Fipni runs as `fipni`, with the full path:

```bash
sudo -u fipni /usr/local/bin/fipni approvals
sudo -u fipni /usr/local/bin/fipni show 12
sudo -u fipni /usr/local/bin/fipni approve 12
sudo -u fipni /usr/local/bin/fipni stop
sudo -u fipni /usr/local/bin/fipni invite bot-name
sudo -u fipni /usr/local/bin/fipni secrets init
```

For the web page, choose its password first, and only then open a link from `fipni web`: until a
password is set, a browser let in by a link needs none for 10 minutes ([web.md](web.md#first-run-setup)).

```bash
sudo -u fipni /usr/local/bin/fipni web password --user admin
```

Secrets ([secrets.md](secrets.md)): the unlock key is `/var/lib/fipni/.fipni/secrets.key`, which
only `fipni` can read. Keep the recovery key `secrets init` shows **off this computer**: your own
account is where agents run. `fipni run` starts its program as `fipni`, not as you. So it hands
out only the secrets you allowed by name (`fipni secrets allow-run NAME`), and it starts only a
program that your own account, where the agents run, cannot change: not a script in your home
folder ([secrets.md](secrets.md#your-own-commands)).

`sudo` asks for your password. Running `fipni` as the administrator (`sudo fipni ...`) is
refused on purpose: files it made would belong to the administrator, and Fipni could no longer
open them. The one exception is `fipni service`, which makes nothing in the data folder.

## 5. Check that the protection is real

Run these **as the user the agents run as** (usually your own):

| Command | Success looks like |
|---|---|
| `ls /var/lib/fipni` | `Permission denied` |
| `/usr/local/bin/fipni approvals --data /var/lib/fipni/.fipni` | a refusal (permission denied) |
| `sudo -k; sudo -n -u fipni /usr/local/bin/fipni approvals` | `a password is required` |
| `sudo -u fipni printenv HOME` (asks the password) | `/var/lib/fipni` |
| `id` | no `docker`, `libvirt` or similar group (`sudo` or `wheel` is fine, as long as the third line asks for the password) |

The fourth line checks that `sudo -u fipni` finds Fipni's data folder without `--data`. If it
prints something else, add `--data /var/lib/fipni/.fipni` to each command.

## Upgrading

**First keep a way back**, while the old version is still running:

```bash
cp /usr/local/bin/fipni ~/fipni-before-upgrade
sudo -u fipni /usr/local/bin/fipni backup
sudo ls -l /var/lib/fipni/.fipni/
```

The first keeps the program you have now (anyone may copy it, so it needs no `sudo`); the
second makes a backup ("Backup made and checked: ..."); the third lists the data folder: note
the `fipni.db.before-upgrade-from-N` files already there.

Then, with the newer [ready-made program](install.md) (without the first line) or the newer source, the same two commands as in step 1:

```bash
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
sudo ./fipni service install
```

It puts the newer program in place, starts Fipni again and waits until it takes connections. The data
and the settings stay, and so does the service file: if yours is not the one this Fipni writes, it says
so and leaves it alone. When the program is the same one, nothing is changed.

Fipni copies its database before upgrading it. If the new version
changes the database, the same list shows a new `fipni.db.before-upgrade-from-N`, dated at the
restart: that copy (or the backup, if pages were edited since) and the program you kept are the
way back ([backups.md](backups.md#going-back-to-an-older-fipni)). The start names these copies with their
dates too (`sudo journalctl -u fipni -n 30`), and prints a WARNING if an older copy was in the way and no
new one was made.

**A large database can take longer than a minute.** Then the command says that Fipni does not take
connections yet. Until it does, commands that open the database themselves (such as `fipni todos`,
`fipni rules` or `fipni invite`) refuse with "the database must be upgraded first". That is
harmless: they changed nothing. Wait until `sudo journalctl -u fipni -n 20` shows "Fipni is
running", then run the command again.

**An install made by hand,** with an earlier version of this guide, has the same user and the same
places, so the same two commands upgrade it too. They say that its service file differs: it lacks
the line `TimeoutStopSec=75s`, which gives Fipni time to finish what it is doing. To have the new file,
move yours away (`sudo mv /etc/systemd/system/fipni.service ~/`), install again, and put lines of your
own back.

## Turning it off for a while

```bash
sudo /usr/local/bin/fipni service stop
```

Success: `Fipni is off.` Agents and the web page get no answer, and nothing is lost. **It comes back when the computer starts again,**
or when you type `sudo /usr/local/bin/fipni service restart`. For an install [as yourself](#the-simple-way-as-yourself), without `sudo`, it
comes back at your next login. [The icon](tray.md) does the same with a click.

To keep only the agents out, there is `fipni stop` instead, [the kill switch](safety.md#when-something-goes-wrong-the-kill-switch): it refuses
them everything, reading too, until you let them back in. The web page stays on for you.

On Windows, a Fipni that has just stopped with an error cannot be turned off for a while, because Windows is about to start it
again. The command says so. `service restart` shows what is wrong.

## Stopping it for good

```bash
sudo /usr/local/bin/fipni service uninstall
```

Success: `Fipni is stopped and does not start by itself any more.` **Only the service is removed.** The
pages, settings, keys and backups stay in `/var/lib/fipni`, and so do the program and the user `fipni`,
so that you can still look at them, or [export](backups.md) the pages. If the service file had lines of
your own, it is kept as `fipni.service.old`. The command prints how to go on later, and how to delete the
rest as well, which cannot be undone.

## The simple way: as yourself

On a computer where **no agent runs commands**, Fipni can run as you, without `sudo`:

```bash
./fipni service install --just-me
```

It puts the program at `~/.local/bin/fipni` and keeps the data in `~/.fipni` (`--data FOLDER` chooses
another place). Fipni then starts when you log in and stops when you log out. `status`, `restart`,
`uninstall` and an upgrade (`./fipni service install`) work as above, all without `sudo`, and you type
the person's commands without `sudo -u fipni`.

> ⚠️ **Approvals are not protected this way.** Whatever runs as you, agents included, can do
> everything in the table at the top: approve its own changes, release the kill switch, read every
> secret. The command says so each time, and so does `service status`.

To have it run from the start of the computer, logged in or not: `loginctl enable-linger`. That is a
setting for all the services of your own, not only Fipni, so Fipni leaves it to you.

[On a Mac](#on-a-mac) and [on Windows](#as-yourself-on-windows) a few things are different.

## On a Mac

`fipni service` works there too, with `launchd`, the Mac's own program for starting services. Everything
above holds, and the two commands of step 1 are the same. The places and a few commands are not.
**Where a guide shows what is on the left, type what is on the right:**

| On Linux | On a Mac |
|---|---|
| `sudo -u fipni /usr/local/bin/fipni ...` | `sudo -H -u fipni /Library/Fipni/fipni ...` |
| `sudo /usr/local/bin/fipni service ...` | `sudo /Library/Fipni/fipni service ...` |
| `/var/lib/fipni` | `/Library/Fipni/home` |
| `sudo journalctl -u fipni` | `sudo tail -n 50 /Library/Fipni/fipni.log` (add `-f` to follow) |
| `/etc/systemd/system/fipni.service` | `/Library/LaunchDaemons/io.github.fipni-app.fipni.plist` |
| `sudoedit -u fipni FILE` | `sudo -H -u fipni nano FILE` |
| `sudo systemctl stop fipni` | `sudo launchctl bootout system/io.github.fipni-app.fipni` |
| `sudo systemctl start fipni` | `sudo /Library/Fipni/fipni service restart` |
| `sudo systemctl daemon-reload` | nothing: `service restart` reads the service file again |

**After `sudo launchctl bootout`, look before you move or bring back `.fipni`.** It can answer while Fipni still
finishes a request, which may take a minute. Wait until `/Library/Fipni/fipni service status` says
`It is NOT running`.

**Do not leave out `-H`.** It gives the command the home folder of Fipni's user. Without it, `sudo` on a Mac
keeps yours, and Fipni looks for its data in the wrong place. In step 5 it is `sudo -H -u fipni printenv
HOME`, and the answer is `/Library/Fipni/home`.

- **Why `/Library/Fipni`:** on a Mac with an Intel processor, Homebrew makes `/usr/local/bin` yours, so whatever
  runs as you could put another program there. For the same reason, keep no program there that `fipni run` is to
  start. In step 5, `id` may show the group `admin`: that is fine, as long as the third line asks for the password.
- **The language** is the word under `FIPNI_LANG` in the [service file](../internal/service/fipni.plist):
  `sudo nano /Library/LaunchDaemons/io.github.fipni-app.fipni.plist`, make `en` into `es`, then `service restart`. If the
  file has a mistake, the command says so, and the Fipni that runs goes on.
- **The messages** go to a file, because a Mac keeps none by itself. Only Fipni's user and the administrator can
  read it, and Fipni empties it when it has grown past a megabyte.
- **An address in use.** A Mac says that an address is in use for up to half a minute after another user's program has
  stopped there. So the first start can take that long, right after you stopped a Fipni of your own: it goes on trying
  for 40 seconds, and its messages say so. `service install --just-me` does not wait: type it again half a minute later.
- **Fipni is less shut in.** On Linux its service file lets it write only in its own folder. On a Mac it can also
  write where every user can, such as `/tmp`. What agents can do to Fipni is the same on both.
- **Backups on another drive** need no line in the service file, only a folder that Fipni's user can write to. But
  macOS may keep a service away from a drive that can be taken out. We have not tried it: look at the health
  page after the restart.
- **macOS may tell you that something was added that runs in the background,** and lists it in System Settings,
  under Login Items. Leave it on there, or the Mac does not start Fipni.
- **As yourself** (`--just-me`): Fipni starts when you log in at the Mac's screen, and a login over the network does
  not count. A Mac has nothing like `enable-linger`. The service file is in `~/Library/LaunchAgents`, and the messages are
  in `~/Library/Logs/fipni.log`. With `--data`, do not choose a folder in Desktop, Documents, Downloads or iCloud Drive:
  macOS asks before a program may read those, and a service may be refused.
- **After `service uninstall`,** a service file with lines of your own is kept in `/Library/Fipni`, with `.old` at the
  end of its name. The commands that delete the rest are the Mac's own ones, and the command prints them. If the one that
  deletes the user answers `-14120`, log in at the Mac's screen and type it there: a Mac may refuse it otherwise.

GitHub installs, upgrades and removes Fipni in both ways on a real Mac with Apple silicon once a week, by hand, and for a version's tag. On one
with an Intel processor it installs, starts and removes it under its own user. Nobody has turned a Mac off and on again yet.

## On Windows

`fipni service` works there too, as a Windows service with a user of its own, called `NT SERVICE\fipni`. Everything
above holds; `--just-me` has [a part of its own below](#as-yourself-on-windows). There is no `sudo`: you open a **PowerShell window as
the administrator** (right-click Start, then "Terminal (Admin)" or "Windows PowerShell (Admin)") and close it when you are done.

**Agents must run under an account that is not an administrator's.** On most Windows computers the person's own
account is one. An agent that works there can ask Windows for the administrator's rights, and one click on "Yes" gives it
everything. Fipni installs all the same and warns you each time. To be safe, make a second, ordinary account in Windows' settings,
and run the agents there.

A [ready-made Fipni](install.md) needs only the last line. The first two build it, in the folder with its source. The last line needs the administrator's window, opened in the same folder:

```powershell
$env:CGO_ENABLED = 0
go build -o fipni.exe ./cmd/fipni
.\fipni.exe service install
```

Then type the person's commands in the administrator's window, in the folder of the installed program. That copy finds its
data by itself:

```powershell
cd "C:\Program Files\Fipni"
.\fipni setup questions
.\fipni web password --user admin
.\fipni invite bot-name
.\fipni approvals
```

**Where a guide shows what is on the left, type what is on the right:**

| On Linux | On Windows, in that folder |
|---|---|
| `sudo -u fipni /usr/local/bin/fipni ...` | `.\fipni ...` |
| `sudo /usr/local/bin/fipni service ...` | `.\fipni service ...` |
| `/var/lib/fipni` | `C:\ProgramData\Fipni` |
| `/var/lib/fipni/.fipni` | `C:\ProgramData\Fipni\data` |
| `sudo journalctl -u fipni` | `Get-Content "C:\ProgramData\Fipni\fipni.log" -Tail 50 -Encoding UTF8` (add `-Wait` to follow) |
| `sudoedit -u fipni FILE` | `notepad FILE` |
| `sudo systemctl stop fipni` | `Stop-Service fipni` |
| `sudo systemctl start fipni` | `.\fipni service restart` |

Check that the protection is real, in an ordinary window **of the account the agents run as**:

| Command | Success looks like |
|---|---|
| `dir C:\ProgramData\Fipni` | access is denied |
| `& "C:\Program Files\Fipni\fipni.exe" approvals` | a refusal (access is denied) |
| `whoami /groups \| findstr S-1-5-32-544` | nothing. A line means that the account is an administrator's |

- **Do not click "Continue"** when Windows says that you have no permission to open `C:\ProgramData\Fipni`. It does not open
  the folder once: it gives your account a right to it, for good. To take that back, in the administrator's window:
  `icacls C:\ProgramData\Fipni /remove:g $env:USERNAME /T`. `service install` closes the folder too. As long as others can look into it,
  or can change Fipni's program, `service restart` refuses and says what to type.
- **To move an existing install** here, copy its data folder, and do not move it: a file that is moved keeps the rights of its old place.
  Stop the old Fipni, then: `Stop-Service fipni`, `Rename-Item C:\ProgramData\Fipni\data data-empty`,
  `Copy-Item -Recurse OLD-DATA-FOLDER C:\ProgramData\Fipni\data`, and `.\fipni service restart`. If other computers use it, delete
  `C:\ProgramData\Fipni\data\tls` before the last one, and give them the new `cert.pem`.
- **To upgrade,** first keep a copy of the installed program and make a backup (`.\fipni backup`). Then get the newer Fipni, ready-made or as
  source, and install it as above. Windows does not let a program that runs be replaced, so Fipni gives the old one another name, starts the new
  one and deletes the old one.
- **Windows' firewall** may keep other computers out. Fipni does not change it. When Fipni is on the network, `service install` and
  `service restart` show the command that lets them in.
- **No links in `C:\ProgramData\Fipni`.** Fipni's commands stop at one in the administrator's window, as Fipni's own user may have put it
  there. They say which it is, and how to delete it. For backups on another drive, choose their folder as the next point says.
- **Backups on another drive** need a folder that is closed to others and open to Fipni:
  `icacls D:\fipni-backups /inheritance:r /grant "NT SERVICE\fipni:(OI)(CI)M" "*S-1-5-32-544:(OI)(CI)F" "*S-1-5-18:(OI)(CI)F"`.
- **`fipni run` starts its program with the administrator's rights** here, and does not check who can change that program. Use it only
  for programs in `C:\Program Files` or `C:\Windows`.
- **The language** is English unless you say otherwise. For Spanish, type `$env:FIPNI_LANG = "es"` before the install. For one that is installed
  already, uninstall it first: the data stays.
- **The messages** go to a file that only Fipni and the administrators can read. Fipni empties it when it has grown past a megabyte.
- **Fipni is less shut in.** It can also write where every user can. What agents can do to Fipni is the same as on Linux.
- **After `service uninstall`,** a service that you had changed is written down in `C:\ProgramData\Fipni\fipni.old`. The command prints
  the lines that delete the rest. Windows may leave an empty folder for Fipni's user in `C:\Users`.

### As yourself on Windows

Only for a computer where **no agent runs commands**: approvals are not protected this way, as [above](#the-simple-way-as-yourself).
It needs no administrator. In an ordinary PowerShell window, in the folder with the program, the one you unpacked or Fipni's source:

```powershell
.\fipni.exe service install --just-me
```

Fipni is then no service but a **task**: an entry in the list of Windows' Task Scheduler, which starts a program when you log in. Its
commands work in the folder of the installed program:

```powershell
cd "$env:LOCALAPPDATA\Programs\Fipni"
.\fipni setup questions
.\fipni service status
.\fipni service restart
.\fipni service stop
.\fipni service uninstall
```

The data is in `.fipni` in your home folder (`--data FOLDER` chooses another place), and the messages are in
`$env:LOCALAPPDATA\Fipni\fipni.log`. `service uninstall` removes only the task: the program and the data stay.

- **It runs only while you are logged in** at the computer's screen or over Remote Desktop. Installed over SSH, it starts at the next
  login, and the command says so.
- **A black window may show for a moment** when Fipni starts. It closes by itself.
- **After an error,** Windows starts Fipni again within a minute. The button "End" in the Task Scheduler does not help for longer than that.
  To stop Fipni, use `service stop`: it stays off until the next login, or until `service restart`.
- **`service restart`, an upgrade and `service uninstall` let Fipni finish what it is doing.** One that has not stopped after 90 seconds is
  ended. When **you log out or turn the computer off**, Windows ends Fipni at once, as a power cut does: what was saved is safe, and a
  request in that very moment can be lost.
- **An administrator's window works too,** and installs Fipni for the account that the window belongs to. When both kinds are installed, add
  `--just-me` to mean this one. An ordinary window is enough, and better: this one can do more harm. It follows no link in the place of
  `$env:LOCALAPPDATA\Programs`.
- **The data folder's name** cannot have a `%` or `$(` in it. Windows would put something else in their place.
- **Windows' firewall:** as above, Fipni shows the command that lets other computers in, and changes nothing. That command needs the
  administrator.
- **A task that you had changed** is left as it is by an upgrade, and written down in `$env:LOCALAPPDATA\Fipni` by `service uninstall`.

GitHub installs, upgrades and removes Fipni both ways on Windows Server at every push to `main` that changes more than the guides. **By hand, one person tried it on one ordinary
PC** with Windows 11 Home (2026-12-24, v0.1.0-rc.2), only with a user of its own: the install with Windows' question for the administrator,
the three checks in the table above, logging out and in, a restart, turning the computer off and on, and the uninstall. All of it worked.
**Nobody has tried there yet:** `--just-me`, an upgrade, other computers that connect, and Windows 10.

## What this does not protect against

- **An agent with administrator rights**, or one that learns the password.
- **A `sudo` session still open:** after typing the password, `sudo` may not ask again for a
  few minutes in that terminal. Run `sudo -k` when you finish, to close it.
- **An agent that runs commands as your own user can change your shell's start-up files**,
  for example to put a fake `sudo` in front of the real one and catch your password. Typing
  the full path, `/usr/bin/sudo`, gets around the simple version of this. Fipni cannot fully
  prevent it: this setup guards against a confused or over-eager agent, not a deliberate
  attack from your own account.
- **The program you install runs once as the administrator.** An agent that works as you could change
  the source or the file between your build and your `sudo`. Build it from a fresh copy of the source, and
  install it right away.
- **Agents that share one user can read each other's key files**, and so act as each other,
  including as a secret's creator: for secrets they count as one. To keep one apart, run it
  under a user of its own, as this guide does for Fipni.
- **While Fipni is stopped, any program on this computer can listen at its address** (a port
  above 1023 needs no special right) and answer in its place: it would receive what agents
  send, their keys included, and could answer them with whatever it likes. Agents that share
  your user gain little from that; it matters for an agent kept under a user of its own. Keep
  Fipni running while agents use it. `fipni web` makes no link while no Fipni runs, for the same
  reason.
