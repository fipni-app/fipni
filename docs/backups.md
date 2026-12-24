# Backups, restore and export

## What you get

While `fipni serve` runs, it makes a backup **every 24 hours** and keeps the newest **14**
scheduled ones. The first is made as soon as anything has happened (anything in the activity
log, `fipni log`: an invite, a to-do, a secret, a rule pack, a page) and a backup is due. Only an
install where nothing has happened yet is skipped.
A backup that came due while Fipni was off is made at the next start. After the computer sleeps
it should catch up shortly after waking (designed that way, **not tested with a real sleep**).
**No backups are made while the server is not running.** To have it start with the computer,
run it as a service ([own-user.md](own-user.md)).

Backups go in a folder next to the data folder, with `-backups` added: `~/.fipni` backs up to
`~/.fipni-backups`.

> ⚠️ **That is on the same disk.** It protects against mistakes and a deleted data folder, not
> against a broken or lost disk. Set `backup_dir` to another drive, or copy the backups
> elsewhere: **Download ZIP** on the web page's [Settings](web.md#settings) sends the latest one to
> your browser, and **Backup now** there makes a new one. Both ask for the web password.

### Another drive, with Fipni as a service

The service file ([own-user.md](own-user.md)) lets Fipni write only in its own folder, so a
backup folder anywhere else must be named in it too, on the `ReadWritePaths=` line, **with a
`-` in front**:

```ini
ReadWritePaths=/var/lib/fipni -/media/usb/fipni-backups
```

The file is `/etc/systemd/system/fipni.service`. Upgrading with `fipni service install` keeps your line. A
Fipni installed with `--just-me` has no such limit, and neither has one [on a Mac](own-user.md#on-a-mac) or [on Windows](own-user.md#on-windows).

Make the folder first, for Fipni's user only, then reload and restart:

```bash
sudo install -d -o fipni -g fipni -m 700 /media/usb/fipni-backups
sudo systemctl daemon-reload
sudo systemctl restart fipni
```

The `-` matters: without it, the service does not start at all while the drive is not
plugged in. With it, Fipni starts and warns (below); restart it once the drive is back. **A
folder under `/home` cannot be used:** the service file hides `/home` (`ProtectHome=yes`), and
naming the folder does not bring it back. Tried on 2026-12-11 with systemd 259, as a service
of one user with the same settings, not as the system service.

**At start, Fipni tries the backup folder** when scheduled backups are on: it makes the folder
if it is missing, lists it and writes a test file there. If that fails, Fipni starts all the
same and says `WARNING: backups cannot be made in the backup folder ...`, and the health page
shows a failed backup at once, until a backup is made there.

> ⚠️ **Backups are not encrypted.** They contain all your pages, history and trash. On Linux
> and macOS only Fipni's user can read them; a copy elsewhere may not keep that protection.

A backup is one zip file with the pages, all old versions, the trash, `conflicts/`,
`config.json` and the database, taken at one moment: changes wait while it is made. **The
certificate and its key are not included.** The database holds only fingerprints of agent
keys, not the keys. **Secrets are in it only locked, and the key that unlocks them
(`secrets.key`) is never included**, so a copied backup gives nobody their values. Each file
is read back and checked before the backup counts.

## Settings (`config.json` in the data folder)

| Setting | Default | Meaning |
|---|---|---|
| `backup_every` | `"24h"` | Time between scheduled backups (`"6h"`, `"30m"`; at least `"1m"`), or `"off"` |
| `backup_keep` | `14` | Scheduled backups to keep (at least 1) |
| `backup_dir` | next to the data folder | A full path, outside the data folder |

You can change the first two on the web page's [Settings](web.md#settings), which counts at once.
Restart Fipni after changing them in the file. The setup wizard asks for all three and fills them in
([setup.md](setup.md)): `fipni setup apply --backup-every 12h --backup-keep 30`.

## When old backups are removed

Only after a new scheduled backup has passed its check, and only **scheduled** backups made by
**this install**. These are never removed:

- backups you made with `fipni backup`;
- another install's backups, even in the same folder. A data folder that was wiped and started
  again counts as a new install, so it cannot push out the old backups;
- anything, **while `fipni check` finds a problem**: an older backup may be the only good one.
  The folder then grows until the problem is fixed. A damaged database counts too: SQLite checks
  the database, and the copy of it that goes into the backup, each time one is made
  ([problems.md](problems.md#damaged-database)).

Manual backups and left-over ones from old installs use disk space until you delete them.

The check each backup makes becomes the latest check on the health page.

`check` looks at the database, current pages and their saved copies, **not at older versions**. Damage to
only an old version would not stop old backups being removed.

## Commands

Put `--data FOLDER` **before** the file or destination if your data is not in `~/.fipni`.

| Command | Does |
|---|---|
| `fipni backup` | Makes a backup now. Works while the server runs. |
| `fipni backups` | Lists the backups in the folder and checks each. Works even if the data folder is gone. |
| `fipni restore FILE` | Restores into a new or empty data folder |
| `fipni export DEST` | Copies current pages to a new folder, or a `.zip`. Stop the server first. |

A failed scheduled backup is written to the server's log as `SCHEDULED BACKUP FAILED` and tried
again after 15 minutes. Fipni also keeps, in its database, the outcome of the latest backup
(scheduled or asked for, with the error if it failed) and when the latest good one was made,
for the [health page](web.md), which shows a failed backup and the latest good one. Before
each scheduled backup Fipni lists the backup folder to see whether one is due; when even that
fails (a folder it may not list, a failing disk), it counts as a failed backup too, with the
error "could not tell whether a backup is due". Look there, or run `fipni backups`, now and
then.

## Restoring

1. Stop Fipni.
2. Find the backup: `fipni backups --data ~/.fipni`. If you had set `backup_dir` and the data
   folder is gone, look in that folder: the setting went with it.
3. Fipni only restores into a new or empty folder. If the old data folder still exists, rename
   it. Keep it until you are happy.
4. `fipni restore --data ~/.fipni /full/path/to/fipni-....zip`

**With Fipni as a service under its own user** ([own-user.md](own-user.md)), type the same steps
like this, one at a time ([on a Mac](own-user.md#on-a-mac), [on Windows](own-user.md#on-windows), with the commands for that system):

```bash
sudo systemctl stop fipni
sudo -u fipni /usr/local/bin/fipni backups
sudo -u fipni mv /var/lib/fipni/.fipni /var/lib/fipni/.fipni-old
sudo -u fipni /usr/local/bin/fipni restore --data /var/lib/fipni/.fipni /var/lib/fipni/.fipni-backups/FILE.zip
sudo -u fipni /usr/local/bin/fipni secrets recover
sudo systemctl start fipni
```

`FILE.zip` is the backup's name in the list from the second command. If there already is a
`.fipni-old`, from an earlier restore, use another name in the third. `secrets recover` is only for
an install that keeps secrets: it asks for your recovery key (below).

The whole backup is checked before anything appears. A damaged or incomplete one is refused and
nothing is created. Fipni then reports the same check as `fipni check`.

**Restore cancels every agent key and open invite, ends every web page login** (its
links and browser sessions) **and clears the web password**, so that access you removed cannot
come back. Agents, page owners and the activity log are kept: run `fipni invite NAME` for each
agent again, `fipni web` for a new link, and `fipni web password --user NAME` to set the web
password again. Each new invite keeps the rights that agent had (the invite says so: "the same rights
as before"); to give other rights, add `--rights`. **On the agent's side, the old key file is still
there, and its key no longer works.** Delete it before `fipni connect` or `fipni join`, or give `--save`
another name: neither writes over a file, and both say so before they ask for the invite code, which is
not used up. If other computers connect, Fipni makes a **new certificate**; give them the new
`cert.pem`, or delete the old `fipni-cert.pem` there and let `fipni connect` fetch the new one.

**Secrets come back locked**, because the backup has no unlock key. Unlock them with your
recovery key: `fipni secrets recover`. **Without the recovery key they are lost.** See
[secrets.md](secrets.md#backups-restore-and-the-recovery-key).

Text you took out of pages with `fipni redact` is still in backups made before: delete those if
that matters, keeping at least one good backup. It may also be in the copies of the database
[from before upgrades](#going-back-to-an-older-fipni): `fipni redact --yes` names them.

Run only one copy of a restored install. Two copies share an install ID; if they also share a
backup folder, each could remove the other's scheduled backups.

If restore is interrupted (power cut), a folder ending in `.restoring-...` may be left next to
the data folder. It is safe to delete; then restore again.

## Export

An export is for reading your knowledge or taking it elsewhere: current pages as Markdown files
in their folders. It has **no history, trash or database, so it is not a backup**. It uses what
Fipni saved, so changes made outside Fipni are not in it.

## Going back to an older Fipni

When a new version changes the database, it first saves the old one as
`fipni.db.before-upgrade-from-N` in the data folder. Which way back to take depends on what was
done since the upgrade. Read `fipni log` before you stop the newer Fipni: it shows that (`--limit
500` for more lines), and it is also your list of what to do again.

- **No page was edited since** (the usual case, when you go back soon): use the saved database. Stop
  Fipni, copy the whole data folder somewhere safe, move `fipni.db`, `fipni.db-wal` and `fipni.db-shm`
  (those that exist) out of the data folder, copy the saved file to `fipni.db`, look at what came
  back ([below](#what-comes-back-without-a-word)), and start the older Fipni.
- **Pages were edited since** (anything that saved a new version: a new text, title or tags, a link
  fixed after a move, `fipni undo`, `accept`, `redact` or `transfer-owner`), **or you are not sure:** restore the backup
  made just before the upgrade, with the older Fipni ([Restoring](#restoring)). It cancels every agent key, and secrets need your recovery key. With
  the saved database and a Fipni from before 2026-12-20, the day of the first public one, an edited page would be stuck: `fipni
  accept` refuses it ("already exists with other content"), and after `fipni revert` no later change
  to it goes ahead. Since then, `fipni accept` and `fipni revert` settle such a page
  ([problems.md](problems.md#after-going-back-to-an-older-fipni)). A backup made after the upgrade
  does not work here: the older Fipni refuses it. **When the older Fipni is from 2026-12-20 or later,** the saved
  database works for edited pages too: before starting it, run `fipni check` with it, then settle
  each edited page it names with `fipni accept` or `fipni revert`
  ([problems.md](problems.md#after-going-back-to-an-older-fipni) says which).

**An older Fipni can drop what it does not know, without a word.** One from before 2026-12-20 reads a page whose sources have
[quotes](knowledge.md#sources), but when it saves that page again, for any reason, the quotes are gone from it. They are still in the page's version
before. Quotes changed nothing in the database, so nothing stops you from starting such an older Fipni on the same data: use the backup made just before the
upgrade, or look at those pages again later.

Either way, everything done since the upgrade is gone from Fipni. The page files, as they were, are
in the copy you made of the data folder, or in the one you renamed to restore.

**Fipni never replaces or deletes a saved copy.** Deleting one is up to you: it takes away that way
back, and with it any text in it that you have since [taken out](secrets.md#taking-a-secret-out-of-a-pages-history)
of your pages. If a file of that name is already there, from an earlier
upgrade, no new copy is made, and going back from the old one would lose everything changed
since then too. This happens, for example, when you went back once and now upgrade again.

Every start names the saved copies in the data folder, with the date of each file, before the
line "Fipni is running". **If an upgrade found an older copy and so made no new one, it says so
with a WARNING,** once: at that start, or in the command that did the upgrade (`fipni check`,
`reindex`, `accept`, `revert` or `transfer-owner --yes`, when one of them is
the first to open the data folder). So read
those lines after upgrading, and check that the copy is dated at the upgrade. If it is not, go
back with the backup made just before the upgrade instead ([Restoring](#restoring); a restore
cancels every agent key). An upgrade that stopped half-way and was tried again warns too: its
copy is then from the first try, minutes earlier, and it is good.

To have a new copy made at the next upgrade, move the old one out of the data folder first.

### What comes back without a word

The saved database knows Fipni as it was at the upgrade. The check compares the page files with it,
so a page made, moved or trashed since shows up as a problem ([problems.md](problems.md)).
**Everything else is as it was at the upgrade, and nothing tells you:**

| What | After going back |
|---|---|
| Agents' keys and rights | A key you revoked or replaced since works again, with its old rights. An agent that joined since, or got a new key, has no access |
| Invites | One that was open at the upgrade can be used until it runs out, even if you cancelled it since |
| The kill switch and pauses | Off, if Fipni was stopped, or an agent paused, only since |
| Approval requests | One you denied since waits again. One approved before the upgrade can be applied, until it runs out |
| Secrets | Old values, and the old list of who may read each. One removed since is back; one stored since is gone |
| To-dos, rule packs, templates | As they were |
| Shared folders | As they were: one you stopped sharing since is shared again. A Fipni from before `fipni share` knows none |
| Automatic access to new secrets | As it was: an agent you stopped it for since has it again. A Fipni from before `fipni secrets auto-grant` knows none |
| The activity log | Ends at the upgrade, so it does not show any of this either |

**So look before you start the older Fipni:** agents are let in as soon as it runs, and these
commands, run with the older program, work while the server is stopped. If you need time, `fipni
stop` first keeps every agent out until `fipni resume`.

- `fipni agents`: run `fipni revoke NAME` again for each agent that should have no access (it cancels
  an open invite too), and `fipni invite --replace --rights LIST NAME` for each that needs a new key.
  **Give the rights yourself:** with a Fipni from before 2026-12-20, an invite without `--rights` is for every right, also
  after a restore. The first line says so when Fipni is stopped, and a paused agent's line says
  "PAUSED".
- `fipni approvals`: `fipni deny NUMBER` for each request you do not want. One already approved cannot
  be denied; the list says until when it can be applied.
- `fipni secrets`: who may read each, and which agents can read every new one. `fipni secrets ungrant`,
  `fipni secrets auto-ungrant` and `fipni secrets remove` again where needed. A value that was changed since must be changed again.
- `fipni todos` and `fipni rules`: what is open, and which packs are on.
- `fipni share`: which folders are shared, and with whom, if that Fipni has the command.

After restoring a backup the same list holds, except for keys, invites and approval requests: a
restore cancels all of them.

Tried on 2026-12-14, before Fipni was public, from one version back to the one before it, both ways, with a change of each kind
made after the upgrade; and again with the version that settles edited pages.
