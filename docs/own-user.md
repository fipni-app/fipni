# Running Fipni under its own user

Approvals, the kill switch and undo are only real if agents cannot do what a person does.
**An agent that can run commands as the user Fipni runs as can approve its own changes, release
the kill switch, or edit Fipni's data directly.** So on a computer where agents run commands,
Fipni must run as a user of its own, and the person's commands must need a password agents do
not have.

This guide is for **Linux with systemd** (Fedora, Debian, Ubuntu and most others). It uses
`sudo`, so it needs the administrator's password. Each step says what success looks like.

## What protects what

| | Who can do it |
|---|---|
| Read or change Fipni's data, keys and settings | only the `fipni` user (its folder is closed to everyone else) |
| Approve, deny, stop, resume, undo, give one agent's pages to another (`fipni transfer-owner`), share a folder (`fipni share on`, `off`), invite, revoke, redact, every `fipni secrets` command, `fipni run`, and changing rule packs (`fipni rules on`, `off`, `set`, `remove`) | only someone who can become `fipni`: with `sudo` and the password |
| Unpause agents, change settings, make or download a backup and change the web password on the [web page](web.md) | someone logged in there who types the web password again. A few everyday settings, Dismiss and Test AI connection need only the login |
| Unlock secrets | Fipni, with `secrets.key`, which only the `fipni` user can read; or you, with the recovery key you keep elsewhere |
| Replace the Fipni program | only the administrator (it lives in `/usr/local/bin`) |
| Read pages and propose changes | agents, through their keys, under the rules |

**For this to hold, agents must not have administrator rights:** no `sudo` password, no rule
that lets them use `sudo` without one, and no membership of groups that amount to the same,
such as `docker`. Check with `id` as the user the agents run as. **Nor may they learn the web
password:** with it they could loosen the settings that hold them back. Keep it in a password manager
that asks before it gives a password out, not in a file.

## 1. Install the program where only the administrator can change it

In the folder with Fipni's source:

```bash
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
sudo install -o root -g root -m 0755 fipni /usr/local/bin/fipni
/usr/local/bin/fipni version
```

Success: the last command prints `Fipni version` and a number.

## 2. Create the `fipni` user

```bash
sudo useradd --system --home-dir /var/lib/fipni --create-home --shell /usr/sbin/nologin fipni
sudo chmod 700 /var/lib/fipni
```

Success: `sudo ls -ld /var/lib/fipni` shows `drwx------` and `fipni fipni`. The user cannot log
in, and has no `sudo`.

Fipni's data folder will be `/var/lib/fipni/.fipni` (`.fipni` in the user's home, Fipni's
default), and its backups `/var/lib/fipni/.fipni-backups`.

## 3. Settings

Fill them in with the setup wizard ([setup.md](setup.md)), run as `fipni`: an agent can lead
the chat, and you run the two commands it gives you. It makes the data folder too:

```bash
sudo -u fipni /usr/local/bin/fipni setup questions
sudo -u fipni /usr/local/bin/fipni setup apply --backup-every 12h
```

Success: `Saved in /var/lib/fipni/.fipni/config.json`, with each change listed. If every answer is
already the default (`--backup-every 24h`, for example) and there is no `config.json` yet, it says
`Nothing to write` instead, with the next steps, and makes no file or folder. That is fine: Fipni uses
the defaults, and makes its data folder when it starts (step 4).

Or, if you already have a `config.json` (for example with `network_listen`), copy it in:

```bash
sudo install -d -o fipni -g fipni -m 0700 /var/lib/fipni/.fipni
sudo install -o fipni -g fipni -m 0600 config.json /var/lib/fipni/.fipni/config.json
```

**Moving an existing install** (instead of starting fresh): stop it, then copy its whole data
folder, as `fipni`:

```bash
sudo cp -a OLD-DATA-FOLDER /var/lib/fipni/.fipni
sudo chown -R fipni:fipni /var/lib/fipni/.fipni
```

Then **make a new network certificate**, because agents may have read the old private key:
`sudo mv /var/lib/fipni/.fipni/tls /var/lib/fipni/tls-old` (Fipni makes a new one at start), and
give every other computer the new `cert.pem`. Delete the old data folder once all is well, so
nobody uses it by mistake.

## 4. Start it as a service

```bash
sudo install -o root -g root -m 0644 internal/service/fipni.service /etc/systemd/system/fipni.service
sudo systemctl daemon-reload
sudo systemctl enable --now fipni
systemctl status fipni
```

Success: `active (running)`. Fipni now starts with the computer, and starts again by itself if
it stops with an error, for example when the Tailscale address is not up yet. Its messages:
`sudo journalctl -u fipni` (add `-f` to follow). Without `sudo`, some systems, such as Debian,
show you none of them.

**There should be no line `WARNING: approvals are not protected`** in those messages. If there
is, someone other than the administrator can change the program file, or a folder on the way to it.
The line names which one: repeat step 1, or give that folder back to the administrator.

## 5. The person's commands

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
open them.

## 6. Check that the protection is real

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

Then build as in step 1, install with the same `sudo install` line, and
`sudo systemctl restart fipni`. Fipni copies its database before upgrading it. If the new version
changes the database, the same list shows a new `fipni.db.before-upgrade-from-N`, dated at the
restart: that copy (or the backup, if pages were edited since) and the program you kept are the
way back ([backups.md](backups.md#going-back-to-an-older-fipni)). The start names these copies with their
dates too (`sudo journalctl -u fipni -n 30`), and prints a WARNING if an older copy was in the way and no
new one was made.

**Give it a moment after the restart.** The server copies and upgrades the database as it
starts, and until it has, commands that open the database themselves (such as `fipni todos`,
`fipni rules` or `fipni invite`) refuse with "the database must be upgraded first". That is
harmless: they changed nothing. Wait until `sudo journalctl -u fipni -n 20` shows "Fipni is
running", then run the command again. (The message's own advice, "run fipni serve once", is
already being done by the service.) Seen in the M7 upgrade: it worked a few seconds later.

## What this does not protect against

- **An agent with administrator rights**, or one that learns the password.
- **A `sudo` session still open:** after typing the password, `sudo` may not ask again for a
  few minutes in that terminal. Run `sudo -k` when you finish, to close it.
- **An agent that runs commands as your own user can change your shell's start-up files**,
  for example to put a fake `sudo` in front of the real one and catch your password. Typing
  the full path, `/usr/bin/sudo`, gets around the simple version of this. Fipni cannot fully
  prevent it: this setup guards against a confused or over-eager agent, not a deliberate
  attack from your own account.
- **Agents that share one user can read each other's key files**, and so act as each other,
  including as a secret's creator: for secrets they count as one. To keep one apart, run it
  under a user of its own, as this guide does for Fipni.
- **While Fipni is stopped, any program on this computer can listen at its address** (a port
  above 1023 needs no special right) and answer in its place: it would receive what agents
  send, their keys included, and could answer them with whatever it likes. Agents that share
  your user gain little from that; it matters for an agent kept under a user of its own. Keep
  Fipni running while agents use it. `fipni web` makes no link while no Fipni runs, for the same
  reason.
- **macOS and Windows** are not covered by this guide.
