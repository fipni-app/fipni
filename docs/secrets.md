# Secrets

A password, key or token does not belong in a page: pages are in every backup, in search, and
in the chats of agents that read them. Fipni keeps secrets apart, **locked**, and hands a value
only to the agent that stored it and to agents you allow.

> ⚠️ Like approvals, this only means something when agents cannot act as Fipni's user. Set Fipni
> up under its own user first: [own-user.md](own-user.md). There, every command below is typed
> as `sudo -u fipni /usr/local/bin/fipni ...` ([on a Mac](own-user.md#on-a-mac), [on Windows](own-user.md#on-windows)).

## How it works, in short

- **Locked** means encrypted with [age](https://age-encryption.org), a small, well-reviewed
  encryption tool built into Fipni. Fipni invents no encryption of its own.
- Each secret's value is locked to: the agent that made it, the agents you allowed, and **your
  recovery key**. Any one of them can unlock it; nobody else can.
- Fipni makes each agent its own key for this (an age *identity*) and keeps it in the database,
  itself locked with Fipni's **unlock key**: a file, `secrets.key`, in the data folder, that only
  Fipni's user can read and that is **never put in a backup**.
- When an agent reads a value, Fipni checks the rules first, then unlocks with **only that
  agent's own key**. So the rule holds twice: a mistake in the checking still cannot unlock a
  value that was never locked to that agent.
- Fipni unlocks by itself, so it can restart on its own. Values are never logged; every read is
  (by name).

## Setting up, once

```bash
fipni secrets init
```

This makes the unlock key and **your recovery key, shown this once**. Fipni keeps only the public
half of the recovery key.

**Save the recovery key now**, somewhere Fipni does not write and agents cannot read: a password
manager, or on paper. Do not leave it in a file on this computer: an agent that runs commands
as you could read it. You need it only if the data folder is lost and you restore a backup.

`fipni secrets` lists the secrets (names only) and says whether they are set up, unlocked or
locked. `fipni serve` says the same when it starts.

## What agents can do

| Tool (MCP) | REST | Does |
|---|---|---|
| `list_secrets` | `GET /api/v1/secrets` | Names, who made each, and whether *you* may read it. Never values |
| `create_secret` | `POST /api/v1/secrets` | Store a new secret. Names look like `GITHUB_TOKEN` |
| `read_secret` | `GET /api/v1/secrets/NAME` | The value, if you made it or a person allowed you |
| `change_secret` | `PUT /api/v1/secrets/NAME` | Ask to change the value of one you made: **always waits for you** |
| `ask_secret_access` | `POST /api/v1/secrets/NAME/access` | Ask to read one another agent made: **always waits for you** |

Each needs a right on the agent's key (see [Rights](#rights-on-keys) below). A value an agent
reads is then in its chat: Fipni tells agents to use it for the task and never repeat it, but
it cannot make them.

## Answering an agent's request

As with page changes ([safety.md](safety.md)), the agent gets a request number to give you:

```bash
fipni approvals           # what is waiting
fipni show 12             # what request 12 asks; a new value is never shown, only its size
fipni approve 12          # shows it the same way, then asks y/N; or: fipni deny 12
```

**Approving a secret request carries it out at once**: the value is unlocked in memory, locked
again to the new list of readers (or the new value is locked), and saved, without being shown.
There is nothing for the agent to apply. If the secret changed since the agent asked,
approving is refused: deny it, and the agent can ask again.

Changing a secret, or who may read it, **always** needs you, whatever `approval_for` says.

## Your own commands

```bash
fipni secrets grant NAME AGENT      # let an agent read a secret
fipni secrets ungrant NAME AGENT    # stop it, from now on
fipni secrets auto-grant AGENT      # let an agent read every secret made from now on
fipni secrets auto-ungrant AGENT    # stop that, for secrets made from now on
fipni secrets allow-run NAME        # let fipni run hand a secret to programs; it asks first
fipni secrets remove NAME           # delete a secret
fipni run --secret NAME -- COMMAND  # start COMMAND with the value in $NAME
```

- **`ungrant`** locks the value again without that agent. **What it already read, it may still
  know.** If that matters, change the secret where it comes from (the website or service that
  issued it), then store the new value.
- **`auto-grant`** is for one agent you trust with everything new: see
  [below](#automatic-access-to-new-secrets).
- **`remove`** also cancels the requests about that secret that are still waiting, and lists
  their numbers. A secret made later under the same name is a new one: approving an old
  request about the removed one is refused.
- **`fipni run`** starts a program with each secret in an environment variable of the same name,
  for example `fipni run --secret GITHUB_TOKEN -- /usr/local/bin/deploy`. The value never
  appears on the screen, in a log or in an agent's chat. The program's exit code is passed on.
  Each use is logged, with only the program's name. **The program runs as the user running
  `fipni`:** under its own user, that is `fipni`, not you. Only that user and the administrator
  can read a program's environment. Because the program runs as that user, `fipni run` is
  careful about two things.
- **Which secrets: only those you allowed, with `fipni secrets allow-run NAME`.** A secret
  reaches a program under its own name, and an agent that may make secrets chooses that name.
  So each secret has to be allowed once before `fipni run` hands it out. `allow-run` shows who
  made the secret and when it last changed, then asks; only `y` allows it, and no option
  skips the question. Type the answer yourself, once you have read what it shows: a command
  that sends the answer in for you (`echo y | fipni secrets allow-run ...`) leaves the reading
  out. If the name looks like a variable that programs obey (`PATH`, `LD_PRELOAD`, a proxy),
  it says so first: a secret is normally a password, a key or a token under a name of its
  own, such as `DEPLOY_TOKEN`. For such a name, what steers a program is the value, so it
  also says that the allowance stays when the value is changed later, and that `fipni show`
  never shows the new value: you would approve that change without seeing it.
  The allowance belongs to that one secret. It stays when the
  value changes, it ends when the secret is removed (that is also how you take it back),
  and a new secret under the same name has to be allowed again. `fipni secrets` shows which
  are allowed. For a secret that is not, `fipni run` starts nothing and names the command.
- **Which program: only one that nobody else can change.** The program's file and every
  folder above it must belong to the administrator or to the user running `fipni`, and
  neither their group nor everyone may write to them. The same goes for a link to the
  program, and for the folders above the link: whoever can change a link decides which
  program it leads to. Under Fipni's own user, a script in your home folder is refused,
  because the agents that run as you could rewrite it. Keep it where only the administrator
  can write, such as `/usr/local/bin` (`ls -ld /usr/local/bin` shows who may). The refusal
  names the file or folder that is in the way. **What `fipni run` cannot check** is what the
  program goes on to read or run: `fipni run ... -- bash /home/you/deploy.sh` starts `bash`,
  which passes, and `bash` then runs a file your agents can edit. Name the program itself.
  On Windows the file is not checked.
- **After an upgrade from a Fipni before `allow-run`,** no secret is allowed yet: allow each
  one you use with `fipni run`, once.

## Automatic access to new secrets

Normally you allow each secret for each agent, one at a time. With `fipni secrets auto-grant AGENT`,
every secret made from then on, **by any agent**, can be read by that agent from the moment it is
saved. Nobody has to ask, and you do not have to approve.

> ⚠️ That agent's key then opens every future secret. Whoever gets its key file gets them all, so
> look after that file more than any other. Agents that share its user can read it too (see
> [below](#what-this-protects-and-what-it-does-not)).

- **Secrets that exist already stay as they are.** `auto-grant` lists those the agent cannot read,
  with the `fipni secrets grant` command for each.
- The agent needs a key with the `secret-read` right; without it the command refuses. If it loses the
  right later, new secrets are not opened to it. `fipni secrets` shows which agents have automatic
  access, and says when one of them gets none now, and why.
- **`auto-ungrant` counts at once, for new secrets.** If a secret is being saved at that very moment,
  nothing is saved and the agent that makes it is told to try again. What the agent could read before
  it still can: the command lists those secrets, with the `fipni secrets ungrant` command for each.
- `fipni secrets ungrant NAME AGENT` takes back one secret, as with any other.
- The new secret is locked to its creator, this agent and your recovery key in one go. The value is not
  unlocked again or shown.
- The log says `auto_grant_on` and `auto_grant_off` when you change this, and `auto_grant_secret`, with
  the agent's name, for each secret opened this way.
- `fipni revoke` ends this too.

## Backups, restore and the recovery key

**A backup holds secrets only locked, and never the unlock key.** A copied backup gives nobody
the values. A restored backup therefore starts with its secrets **locked**: names show, values
cannot be read. To unlock them:

```bash
fipni secrets recover
```

It asks for your recovery key (paste it and press Enter; it is never taken from the command
line, where the shell would keep it in its history). Fipni checks it is the right one, makes a
new unlock key and new keys for each agent, and locks every value again, all in one step. A
restore also cancels every agent's key: invite them again, and they can read what they could
before. An agent with [automatic access](#automatic-access-to-new-secrets) keeps it, but a secret
made before it has joined again is not opened to it.

> 🔴 **Without the recovery key, restored secrets cannot be read by anyone**, not even you.
> They are lost. Then remove them (`fipni secrets remove NAME`) and run `fipni secrets init`
> again for new keys, and store each value again from where it came from.

The recovery key shows on the screen while you paste it, as an invite code does in
`fipni join`. Do it in your own terminal, not in a chat or a recorded session.

Neither `recover` nor `init` needs Fipni restarted: a running Fipni notices that its unlock key
changed and uses the new one from the next request.

If `init` or `recover` is cut off (a power cut, say), a file whose name starts
`.fipni-new-secrets.key-` may be left in the data folder: a new unlock key that never took its
name. If `fipni secrets` then says LOCKED, it may be the key the database expects: move
`secrets.key` aside and rename that file to `secrets.key`; if `fipni secrets` still says LOCKED,
put the old one back. If `fipni secrets` says unlocked, delete the waiting file.

## Rights on keys

When you invite an agent you choose what its key may do:

```bash
fipni invite NAME                                  # a new name: everything (default)
fipni invite --rights pages-read NAME              # read pages only
fipni invite --rights pages-read,secret-names NAME # also see secret names, never values
```

| Right | Lets the key |
|---|---|
| `pages-read` | search, browse and read pages, their history, the trash and the log; see the to-do list |
| `pages-write` | make, change, trash and restore pages; add to-dos, hand off work and take, finish or cancel to-dos (needs `pages-read`) |
| `secret-names` | see which secrets exist, never their values |
| `secret-create` | store new secrets, and ask to change its own (needs `secret-names`) |
| `secret-read` | read secrets it made or was allowed to read, and ask to (needs `secret-names`) |

`fipni agents` shows each agent's rights and who invited it. To change them, give the agent a new
key: `fipni invite --replace --rights ... NAME`, then join again. Until the agent joins with the
new invite, its old key keeps its old rights: `fipni agents` shows those, and the open invite's
rights on a line of their own ("the open invite's key may: ..."). An invite that runs out
unused changes nothing and is no longer shown. **Rights grow only when you type them:** for a
name Fipni knows, an invite without `--rights` (with or without `--replace`, and after a
restore) keeps the rights on record for it: those of its open invite, else of its key, else of
an invite it never used. `--rights all` gives every right. **A key never holds more than
whoever invited it:** only you invite today, but Fipni enforces the rule for when agents may.
Agents that joined before rights existed have all of them.

## Secrets in pages: the write scanner

Fipni refuses a page (new, changed or restored from the trash) whose title, text or sources (with
their quotes) look like they hold a secret, and tells the agent what kind and on which line, or in
which source, never the value. A page refused on its way out of the trash stays there: take the
secret out with `fipni redact --yes ID`, and the agent can bring it back. The tags are
checked too, every tag that a new page or a change sends, those the page already has included, and
every tag of a page on its way out of the trash: a page that has such a tag is saved with tags again
only without it. A change that sends no tags leaves them as they are. It looks for
private key blocks; tokens in well-known formats (Fipni's own keys, invite codes, web page
links and sessions, GitHub, GitLab, AWS, DigitalOcean, Slack, Telegram bots, Hugging Face, xAI,
Stripe, Google, JSON web tokens, `Bearer` headers, and OpenAI and Anthropic-style `sk-` and
Tailscale's `tskey-` keys with a digit in them); a password inside an address
(`scheme://user:password@host`); and lines such as `PASSWORD=...`, `api_key: ...` or
`contraseña: ...` with a value of 8 or more characters, at least one of them a digit or a symbol
(`-`, `_` and `.` do not count as symbols).

Markdown marks may stand around the name and the value (`**Password:** ...`). In a row of a table,
a line that starts with `|`, the value may also be in the next cell (`| password | ... |`).

Ordinary sentences pass, such as "The password: generated at the first start". Markdown marks
around a value do not count for its 8 characters, and punctuation at its end counts for them but
not as the symbol. The short name `pass` must start a word (`db_pass` and `dbPass` do, `compass`
does not).

Placeholders pass: `TOKEN=<in Fipni secrets>`, `${DB_PASSWORD}`, `$DB_PASSWORD`, `{{password}}`,
`%PASSWORD%`, `$(a command)`, `********`, `changeme`. The shape must be whole: a value that only
starts with such a sign is judged like any other. A file path (`/run/...`, `~/...`, `./...`) and a
Markdown link pass too, and so does a value that is only a date, written as `2026-12-14`.

Two ordinary ways of writing pass too, and the rest of their line is still checked:
- a round of work with its date and a list of packages, such as "The 2026-12-17 pass: libtiff6 4.7,
  ntfy". It must be written just so: "The", the date, `pass:`, a name in small letters, and a comma
  after it or its version;
- a command written as code after a sentence that ends in "password:", such as "without the
  password: `DISPLAY=:0 sudo -A ...`". Every setting before the command must be a screen's number
  (`:0`) or a file path.

A page's path is checked as well, when it is chosen: for a new page, a move, or a page brought
back from the trash to a new path. A page that already has such a path can still be changed, and
moved to a better one.

**It is a net, not a guarantee.** It misses:
- a password made only of letters, also with `-`, `_` or `.` between them
  (`correct-horse-battery`) or with punctuation only at its end;
- a password that is a date, written as `2026-12-14`;
- a password of fewer than 8 characters;
- a password made of several words with spaces between them;
- a password in a table that names it only at the top of a column, or whose rows do not start
  with `|`;
- a value that starts like a file path, with `/`, or with a whole placeholder;
- a password in small letters and digits written just like such a list of packages, and one inside
  a command;
- a name in another language, except `contraseña` (`clave` is not looked for: it has too many
  ordinary meanings);
- any secret in an unknown format with no telling name before it.

There is no switch to turn it off: an agent that hits a false alarm rewords the page.

## Taking a secret out of a page's history

Text saved before the scanner, or a value it missed, stays in every version of the page. To
take it out:

```bash
fipni redact PATH                            # shows what it would take out, changes nothing
fipni redact --yes PATH                      # does it, in every saved version
fipni redact --revision 3 --line 7 PATH      # a whole line the scanner does not recognise
fipni redact --revision 3 --source 2 PATH    # a whole source (the 2nd), the same way
```

The scanner looks at the title, the tags, the text and the sources (with their quotes) of each version. A tag goes
whole. One that the scanner does not recognise stays in the versions that have it: no option names a tag, and an
agent can only leave it out of the page's next version. A private key goes whole, from its first line to its last, also when `--line` names its first
line. Options go before the page, as for every `fipni` command; the dry run prints the exact command
to type. Stop the server first (as for `accept` and `revert`). A page in the trash is named by its ID.
What it shows says where, never what. Each version keeps its number, author and time, and
the activity log keeps every line, plus one saying a redaction happened. If the current version
is redacted, the scrubbed text is saved as a new version by `person`.

**Requests to change the page are cancelled,** those that wait for you and those you approved that
are not applied yet, because Fipni keeps the text that each would save. It cancels all of them, also
one that has nothing to do with what you take out, and it names their numbers, in the dry run too.
The agents can ask again. Requests to trash the page, move it or bring it back hold no text and stay.

Then Fipni writes its database (`fipni.db`) afresh, so that neither its search index nor those requests
keep a copy of the old words, and a backup made after the redaction does not hold them. If a redaction was cut off (the power went,
or the disk was full), run the same command again **with `--yes`**, also when the run without it
finds nothing: `--yes` cancels those requests and writes the database afresh every time.

**What redaction does not reach:** older backups (they still hold the old text; delete them
if that matters, keeping at least one good one); a page's path (move the page, but the old path
stays in the activity log and keeps leading to the page); the same words elsewhere in Fipni (another
page, also one that quotes this one, a request to make or change another page, a to-do); copies in the data folder's `conflicts/`
folder; the copies of the database that Fipni keeps from before upgrades; and agents' chats. If it was a
real secret, change it at its source too.

**The copies from before upgrades** are the files `fipni.db.before-upgrade-from-N` in the data folder.
When there are any, `fipni redact --yes` names each one with its date at the end. The redaction itself
can have made the newest, when it is the first command after an upgrade. Fipni does not delete them: each
is the way back from that upgrade ([backups.md](backups.md#going-back-to-an-older-fipni)). If the text
matters more than that way back, delete the file yourself.

## What this protects, and what it does not

| | Protected? |
|---|---|
| A copied database or backup | **Yes**: values and agents' keys are locked; the unlock key is not in it |
| An agent reading a secret it was not allowed | **Yes**, twice: the rule, and the encryption |
| An agent changing a secret, or who may read it | **Yes**: only you approve |
| Someone who can act as Fipni's user, or as the administrator | **No**: they can read the unlock key |
| Agents that share one user on this computer | **No, between them**: see below |
| A value once an agent has read it | **No**: it is in that agent's chat and memory |

**Agents that share one operating-system user count as one.** Each can read the others' key
files, so each can act as the others, including as a secret's creator. On a computer where,
say, three agents run as you, a secret any of them may read can in practice be read by all
three. The rule still separates agents on other computers, or under other users. To keep one
agent's secrets from another on the same computer, run it under a user of its own (as
[own-user.md](own-user.md) does for Fipni).
