# Setting up Fipni by chatting

The setup wizard asks the questions a new install needs, such as how often to make a backup,
and writes the answers into `config.json`, the settings file in the data folder. It is made to
be **run by an AI agent in a chat**: the agent runs the commands and asks you the questions
one at a time, in English or Spanish. You can also run it yourself.

The wizard is a command on the computer Fipni runs on, `fipni setup`. It is not a page or an
address an agent reaches over the network, so an agent does not need a key to use it.

## What it asks, and what it never touches

It asks about nine things: the language, how often to make a backup, how many to keep, where
to keep them, whether other computers may connect and the names they use, the folder depth
warning, when a page's source counts as old, and when a to-do counts as stale.

It **never changes the safety settings** (`approval_for`, `agents_may_stop`, `brake_window`,
`brake_changes`): the wizard is run by an agent, and an agent must not be the one who loosens
its own locks. You change those yourself, on the web page's [Settings](web.md#settings) or by editing
`config.json` ([safety.md](safety.md)).
The same goes for inviting agents (`fipni invite`), rule packs (`fipni rules`) and setting up
secrets (`fipni secrets init`). It also never changes `listen`, the address for this computer.
Nor does it ever turn on the AI helper (`ai_url`, `ai_model`): that sends page text to a
model, and only you make that choice, in the same two places ([ai.md](ai.md)).
Nor `trusted_proxies`, the reverse proxies whose word Fipni takes for a browser's address: a
wrong entry would let a browser get round the web page's login lockout, and let MCP be used under
another name ([reverse-proxy.md](reverse-proxy.md)).

## The commands

Put `--data FOLDER` before the word if the data folder is not `.fipni` in your home folder.

| Command | Does |
|---|---|
| `fipni setup questions` | The questions, each with its value now, what it is for, what is recommended, and the option that answers it. Changes nothing |
| `fipni setup apply --OPTION VALUE ...` | Saves the answers given. Every other setting in `config.json` stays as it was |
| `fipni setup show` | Every setting with its value now: the wizard's, and your own |

The options of `apply`, one per question:

| Option | Example | Setting |
|---|---|---|
| `--backup-every` | `24h`, `6h`, `168h` (a week), `off` | `backup_every` |
| `--backup-keep` | `14` | `backup_keep` |
| `--backup-dir` | `/media/usb/fipni-backups`, or `default` | `backup_dir` |
| `--network-listen` | `192.168.1.20:8766`, `0.0.0.0:8766` for [any IP](network.md#any-ip), or `off` | `network_listen` |
| `--network-names` | `mypc.example,mypc`, or `none`; in [a container](docker.md) also `192.168.1.20` | `network_names` |
| `--depth-warning` | `10` | `depth_warning` |
| `--source-max-age-days` | `180` | `source_max_age_days` |
| `--todo-stale-days` | `30` | `todo_stale_days` |

The language is not in `config.json`: `FIPNI_LANG=es` or `FIPNI_LANG=en` chooses it, for the
wizard as for every command. For Fipni as a service, it is in its service file
([own-user.md](own-user.md#2-settings)).

## What a good setup chat looks like

1. The agent runs `fipni setup questions` (with `FIPNI_LANG=es` for Spanish) and reads it.
2. It asks you each question in plain words, one at a time: what it is for, the value now,
   what is recommended. You answer in your own words.
3. It runs `fipni setup apply` with one option for each answer that differs from now, and shows
   you the whole output: each setting as before -> after, then your next steps, and a last line on
   running them as Fipni's own user ([own-user.md](own-user.md)). On a new install where you keep
   every default, it still gives one answer as it is, such as `--backup-every 24h`, so that you get
   the next steps.
4. You do the next steps yourself: start Fipni (or restart it, since Fipni reads its settings
   when it starts), invite each agent with `fipni invite NAME`, and if you want secrets, run
   `fipni secrets init` once. `fipni setup show` shows the safety settings, which you change by hand.

`apply` checks the answers as Fipni checks them when it starts, before writing anything. An
answer Fipni would refuse, such as a backup folder inside the data folder, is refused and
nothing is written. A safety option is refused the same way. If `config.json` already has a
mistake, you fix it by hand first: the wizard does not guess what was meant. The file is
replaced all at once, so a crash halfway leaves the old settings whole.

If every answer is already the value now, `apply` writes nothing. With no `config.json` yet, it
says that these are Fipni's defaults, which it uses without a file, and still gives the next steps.

For other computers, the question lists this computer's private addresses, each ready to answer with and
with the network connection it is on, such as `tailscale0`. If the address you choose is not one of this
computer's addresses right now, `apply` saves it and warns you: Fipni will not start until the address is
there (for example, until Tailscale is on). With any IP, `apply` says what that opens and what the
certificate will cover.

## On an install that runs as its own user

There ([own-user.md](own-user.md)), the data folder belongs to the `fipni` user, and the agent
cannot read or write it. That is on purpose. The wizard says so and gives the command to use
instead. Then you run the two commands ([on a Mac](own-user.md#on-a-mac), [on Windows](own-user.md#on-windows)),
and the agent leads the chat:

```bash
sudo -u fipni /usr/local/bin/fipni setup questions
```

Paste the output into the chat. The agent asks you the questions and writes the `apply` line
for you to run, for example:

```bash
sudo -u fipni /usr/local/bin/fipni setup apply --backup-every 12h --backup-dir /media/usb/fipni-backups
```

Success: `Saved in /var/lib/fipni/.fipni/config.json`, with each change listed. Then
`sudo /usr/local/bin/fipni service restart`. A backup folder on another drive must
also be named in the service file, or every backup fails: see
[backups.md](backups.md#another-drive-with-fipni-as-a-service).

## Moving an old install

`fipni restore` needs an empty folder, and the wizard's `config.json` would make it not empty.
So **restore first** ([backups.md](backups.md)): the backup brings its own settings. Then run
the wizard to change any of them.
