# When `fipni check` finds a problem

`check` only reports. It never changes a page; it only keeps its outcome (when, and what it
found) for the health page, as the check at every start and with every backup does. **Stop the server before running `check`,
`reindex`, `accept` or `revert`.** Add `--data FOLDER` if your data is not in `~/.fipni`.
Run these commands as the same user Fipni runs as.

Before fixing anything you care about, make a backup with `fipni backup`
(see [backups.md](backups.md)).

`accept PATH` takes the page path, not the file name: for `pages/garden/plan.md` it is
`garden/plan`. For a file under `trash/<id>/...`, `revert` takes the `<id>`.

| Report | What it means | What you can do |
|---|---|---|
| changed outside Fipni | Something else edited the file | `fipni accept PATH` keeps the file as a new version. `fipni revert PATH` puts back Fipni's version. |
| the file is missing | The file was removed or renamed | `fipni revert PATH` (or the ID, if it was in the trash) puts it back. |
| Fipni has no record of this file | A file was added by hand, or the database was lost | A file you added under `pages/`: `fipni accept PATH`. Lost database: `fipni reindex`. |
| the saved copy of the current version is missing or damaged | The spare copy under `revisions/` is bad | If the page file itself is good (no other report for it), move the bad copy out of the data folder, then copy the page file to that name. Until then no change to that page goes ahead (an edit, a move, the trash, bringing it back, a link fix after a move, `fipni undo`, `fipni redact`), and Fipni repairs nothing on its own. |
| a change was interrupted and cannot be settled | A crash happened and the files match neither the old nor the new state | See below. The page cannot be changed until then. |
| not an ordinary file | A link or special file is in the data folder | Move it out of the data folder, then check again. |
| the database is damaged, or could not be read (`fipni.db`) | SQLite's own quick check does not pass: part of the file is bad, often because of a failing disk | See "Damaged database" below. |
| the copy of the database made for a backup is damaged, or could not be read (`fipni.db`) | The database is in order, but the copy that went into the latest backup is not | Run `fipni backup` again. If it happens again, suspect the disk that holds the data folder. |
| saved versions newer than Fipni's database are in revisions/ | The database is older than the files, as after going back to an older Fipni: no new version of the page can be saved | `fipni revert PATH` (or the ID, for a page in the trash) moves them into `conflicts/` and names each. If the page was also changed outside Fipni and you want that change, `fipni accept PATH` instead. See "After going back to an older Fipni" below. |

Whenever `accept` or `revert` replaces a file, the other version is kept in `conflicts/`.
Fipni never deletes anything there.

## After going back to an older Fipni

With the saved database ([backups.md](backups.md#going-back-to-an-older-fipni)), a page edited since
the upgrade is reported as changed outside Fipni, and its saved versions from after the upgrade are
still in `revisions/` (a Fipni from 2026-12-20 on, the day of the first public one, reports those too). Fipni never writes over a saved version,
so no new one can be saved until they are out of the way.

- **Since then,** `fipni accept` and `fipni revert` first move those later versions into
  `conflicts/`, name each one, then work as usual. Nothing is deleted.
- **Before 2026-12-20,** neither command settles such a page fully. It stays as it is, and nothing is lost,
  until a newer Fipni runs one of them.
- **A page reverted by a Fipni from before 2026-12-20** matches the database, but an agent's next change to
  it is refused ("... already exists with other content"). A newer Fipni's check reports it ("saved
  versions newer than Fipni's database"); run `fipni revert` on it (`fipni accept` says the file
  already matches). The older check passed it.
- **A page redacted since the upgrade** cannot be reverted: its old saved version was rewritten.
  `fipni accept` works.

## Interrupted changes

- **An interrupted save:** use `accept PATH` or `revert PATH`. The unfinished new version is
  moved to `conflicts/`. If the page was never created, `revert` reports "no such page":
  either `accept PATH`, or move the file out of the data folder and start Fipni again.
- **An interrupted delete, restore or move:** two places are involved: under `pages/` and `trash/`,
  or, for a move, the old path and the new one under `pages/`. Compare them, move the wrong one out
  of the data folder, then start Fipni again. Do not delete it until you are sure.

## Damaged database

Fipni starts all the same when it can still read what it needs, and older backups are kept until
the check passes again. Fipni repairs nothing on its own. The check is SQLite's `quick_check`: it
reads the whole file, but does not compare the indexes with their tables, and it cannot tell
whether a well-formed value is the right one.

1. Stop Fipni, and copy the whole data folder somewhere safe, on another disk if you can.
2. Run `fipni backup`. **If it is made,** it holds the whole database, written afresh, which puts
   a damaged index right. Rename the data folder and restore that backup
   ([Restoring](backups.md#restoring)). If the restore says "Check passed", Fipni could read all of
   it.
3. **If it fails** ("copying the database: ... malformed"), part of the data itself cannot be read.
   Scheduled backups fail too, and the health page shows it. `fipni backups` lists the
   earlier backups: restore the newest one with "problems 0". The restore checks the database
   again, which matters for a backup made before Fipni looked at it (before 2026-12-20). What changed
   after the backup is not in it, but the page files are still in the folder you renamed, under
   `pages/`.

A restore cancels every agent key, and secrets come back locked
([backups.md](backups.md#restoring)).

**When Fipni does not start** and says "database disk image is malformed" or "file is not a
database", it cannot read a part it cannot do without (such as the pages, or who may come in). The steps are
the same; `fipni backup` may still work.

## Lost database

`fipni reindex` rebuilds the search index. It also adds a record for each page file that is identical to the saved copy of its
revision, when no later revision exists. It never changes files or existing records. It
passes over a page with an interrupted change: the change stays noted, `check` still
reports it, and the page is left out of search until you `accept` or `revert` it (above). Files it
cannot trust stay in the report. Accepting one of those makes it a **new** page with a new ID,
so its old versions are no longer linked to it.

**Restoring a backup is usually better** (see [backups.md](backups.md)). A rebuilt database
gets a new install ID, and the agents, keys, invites and activity log **cannot** be rebuilt
from files: every agent would need a new invite. Page owners are in the files and survive.
