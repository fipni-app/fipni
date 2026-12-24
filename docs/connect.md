# Connecting an agent

Each agent has **its own key**. Agents on Fipni's own computer connect to
`http://127.0.0.1:8765/mcp` (MCP over HTTP). Agents on other computers use the encrypted
address: see [network.md](network.md), or [reverse-proxy.md](reverse-proxy.md) if a proxy stands in
front of Fipni. **`fipni connect` sets this up.** Every request carries the key:

    Authorization: Bearer <key>

## In one command

`fipni connect` goes the whole way: it trades an invite code for a key, tries the key, and prints what
to paste into the agent's program. While `fipni serve` runs, in another terminal:

1. `fipni invite claude-pc` (add `--data FOLDER` before the name if your data is not in
   `~/.fipni`). It prints a code that works once, for 24 hours, and under it the `fipni connect`
   command to type. Add `--rights LIST` before the name to give a key less than everything, such as
   `--rights pages-read` ([the rights](secrets.md#rights-on-keys)).
2. Type that command on the agent's computer, with the program added at the end if it is one of
   `claude`, `codex`, `grok` or `opencode`:

   ```bash
   fipni connect --url http://127.0.0.1:8765 --save ~/claude-pc.key --for claude
   ```

   Paste the code when asked. The key goes into the file, which only you and this computer's administrators can
   open, and is not shown. Where that cannot be so, as on most USB sticks, Fipni warns you. It does so too when others can open
   a key file that was there before.
3. Paste what it prints, as the text beside it says. Then ask the agent: *Call Fipni's start_session and
   tell me what it says.*

**Fipni changes no other program's settings**; you paste them yourself. No text that it prints holds the
key, only the file where it is. Without `--for`, it prints what any program needs, and what an agent
without MCP needs for [REST](rest-guide.md).

**For an agent on another computer**, `fipni invite` prints a second command, with `https://` and
`--fingerprint`. The fingerprint tells Fipni's certificate from every other one: `fipni connect` fetches the
certificate, refuses any other, and saves it next to the key as `fipni-cert.pem`. See
[network.md](network.md). **Only run a command that came from your own Fipni's `fipni invite`**, by a way
that you trust: it says where the code and the key are sent.

**The same command again** asks for no code when the key file is there. It tries the key and prints the
text once more, also for a key that you got with `fipni join`. So you can run it later with another
`--for`, or to see whether Fipni still answers. When Fipni refuses something, it says why, which most agent
programs do not show.

**With more than one Fipni,** each has keys of its own, but two of them can print the same file name for an agent. Give
`--save` a file in a folder of its own for each, as `fipni-cert.pem` goes there too. `fipni connect` tries a key that it finds in
the file, and so shows it to the Fipni that you name.

## Give an agent a key

`fipni connect` does this part too. To get only the key, trade the code with `fipni join`:

```bash
fipni join --url http://127.0.0.1:8765 --save ~/claude-pc.key
```

`fipni agents` lists agents. `fipni revoke NAME` ends access at once, and that name cannot be
used again. If a key is lost: `fipni invite --replace NAME`, then connect again; the new key keeps
the agent's rights. The old key works until then.

**If the old key file is still there,** move it aside first, or give `--save` another
name: `fipni connect` and `fipni join` never write over a file. They say so before they ask for the code,
as they do when `--save` names a folder or a file in a folder that does not exist, and the code is not
used up. **`fipni connect` uses the key that is there for as long as Fipni takes it**, and then asks for no
code: when you replace a key that others may have seen, the old file must be out of the way, or the old key goes on working.
Once the new key is saved, delete the old file. The file must hold the key alone, as Fipni writes it: `fipni connect`
says how to put it right if an editor has added something. After a restore, every old key is already dead
([backups.md](backups.md#restoring)).

Do not paste a key into a chat or a config file.

**What this does not protect:** commands the agent runs may be able to see its key: in the variable that
the program was started with, or in the file. An agent running as the same user as Fipni can also change
Fipni's data directly, or run `fipni invite` for itself. Agents that run as the same user can read each
other's key files, so for secrets they count as one
([secrets.md](secrets.md#what-this-protects-and-what-it-does-not)).

## Claude Code

`fipni connect ... --for claude` prints a `claude mcp add-json` command. Paste it once. It adds Fipni for
all your projects, with a small command that reads the key from its file each time Claude Code connects. So
on Fipni's own computer you start `claude` as always. In Claude Code, `/mcp` shows `fipni` as connected.

- **On another computer**, Claude Code must also trust Fipni's certificate, so start it as printed, with
  `NODE_EXTRA_CA_CERTS`. If that variable is already set for something else, make one file with both
  certificates for it, and leave `fipni-cert.pem` as it is: `fipni connect` takes it only with Fipni's certificate alone.
- **On Windows**, the key is given in a variable instead, `FIPNI_KEY`, each time you start Claude Code, and taken out
  of the window again when Claude Code ends. Not tried yet there.
- **"MCP server fipni already exists"**: `claude mcp remove --scope user fipni` takes the old one out. That is
  also how to undo it all.

**For one session only**, without changing Claude Code's settings: make a file `fipni-mcp.json` with this
text. It holds the **name** of a variable, not the key:

```json
{"mcpServers":{"fipni":{"type":"http","url":"http://127.0.0.1:8765/mcp",
  "headers":{"Authorization":"Bearer ${FIPNI_KEY}"}}}}
```

Then start Claude Code with the key in that variable (bash shell):

```bash
FIPNI_KEY="$(cat ~/claude-pc.key)" claude --mcp-config ~/fipni-mcp.json
```

## Codex

`fipni connect ... --for codex` prints a `codex mcp add` command to paste once, and how to start Codex from
then on: with the key in the variable `FIPNI_KEY`, and on another computer with the certificate in
`CODEX_CA_CERTIFICATE`. `codex mcp remove fipni` undoes it.

Do not use `SSL_CERT_FILE` for the certificate: it takes the place of all the others that Codex trusts, OpenAI's
included.

## Grok Build

`fipni connect ... --for grok` prints a `grok mcp add` command to paste once, and how to start Grok Build
from then on: with the key in `FIPNI_KEY`, and on another computer with the certificate in
`GROK_EXTRA_CA_BUNDLE`. `grok mcp doctor fipni` tries it, and `grok mcp remove --scope user fipni` undoes it.

> ⚠️ **Grok Build also reads Claude Code's settings.** If Claude Code has Fipni and Grok Build does not, Grok
> Build uses Fipni **with Claude Code's key**, and Fipni writes down its work under Claude Code's name. Give
> Grok Build an invite and a key of its own.

## OpenCode

OpenCode can use Fipni over MCP or over REST. Give it its own key, as above. For REST, a
read-only or scoped key is enough, such as `--rights pages-read` or
`--rights pages-read,pages-write`.

### Over MCP

`fipni connect ... --for opencode` prints this, with your address, for `~/.config/opencode/opencode.json`. It
holds the **name** of a variable, not the key. `"oauth": false` is needed because Fipni uses that key,
not a sign-in in the browser:

```json
{
  "mcp": {
    "servers": {
      "fipni": {
        "type": "remote",
        "url": "http://127.0.0.1:8765/mcp",
        "oauth": false,
        "headers": {
          "Authorization": "Bearer {env:FIPNI_KEY}"
        }
      }
    }
  }
}
```

If the file has settings already, add only what is new. Then start OpenCode with the key in that variable
(bash shell):

```bash
FIPNI_KEY="$(cat ~/opencode.key)" opencode
```

From another computer, OpenCode must also trust `fipni-cert.pem`, with `NODE_EXTRA_CA_CERTS`, as the printed
command does. When OpenCode is started from a desktop launcher, put this in `~/.bashrc`:

```bash
export NODE_EXTRA_CA_CERTS=/path/to/fipni-cert.pem
```

### Over REST

Leave MCP off for Fipni. In `~/.config/opencode/AGENTS.md`, tell OpenCode to read
[rest-guide.md](rest-guide.md) before working, and to keep the key in its file. OpenCode then
uses the REST API with curl, as that guide shows.

## Other agent apps

An app on another computer needs either:
- **MCP over HTTP** with a custom `Authorization` header, **and** a way to trust
  `fipni-cert.pem`; or
- the ability to make HTTPS requests that trust that file, for the [REST API](api.md) (a short guide for agents: [rest-guide.md](rest-guide.md)).

**REST or MCP.** Use REST for a local model: its smaller context window gets bogged down by
MCP tool schemas. Use MCP for a cloud app. In one test with Claude Code, MCP cost less: a small job, measured on 2026-12-20, cost about a quarter more
over REST than over MCP. Other apps may differ. REST is also for agents that cannot use MCP.

**On Windows, REST as that short guide shows it needs a bash shell,** such as the one that comes with Git for Windows. PowerShell takes neither the guide's
code nor the line for it, `FIPNI_URL=... FIPNI_KEY_FILE=...`, that `fipni connect` prints without `--for`. MCP needs no such shell. Nobody has tried REST
that way on Windows yet.

**An app that runs in a browser cannot use MCP here.** Fipni refuses every MCP request with an `Origin` header
(`403`), which browsers add to what a web page sends.

Apps that can only start a local MCP program ("stdio") cannot connect in this version.

## Tested

On 2026-12-23, on one computer with Linux, the texts that `fipni connect` prints were pasted unchanged, at the
plain and at the encrypted address, with the key in a folder with a space and a quote in its name:

| Program | What was seen |
|---|---|
| Claude Code 2.1.357 | connected; real sessions called `start_session` at both addresses |
| Codex 0.179.0 | connected; no session with a model was run |
| Grok Build 1.0.116 | connected, and listed Fipni's tools; no session with a model was run |
| OpenCode 2.6.6 | connected; no session with a model was run |

With a wrong key, all four failed to connect, and without the certificate all four refused the encrypted address.
Newer versions may want another text: if one does not work, use what `fipni connect` prints without `--for`,
and the program's own guide.

**Not tried yet:** these programs on a Mac or on Windows, and from another computer.

## Tools

| Tool | Does |
|---|---|
| `start_session` | **Call first, in every chat:** the current work, your rule packs, inbox, news on work you handed off, waiting requests, and what others changed since you last started |
| `search` | Find pages by words, folder or tag; with the AI helper on, also by meaning (`by_meaning`, [api.md](api.md)) |
| `index` | Overview of all pages and tags, or of one folder |
| `browse` | What is directly inside a folder |
| `read_page`, `page_history` | Read a page or an earlier version. A page that was replaced says so, and by which page; the list of versions says who saved each, when and why |
| `page_links` | Which pages a page links to, and which link to it; look before moving or trashing one. Links are written `[text](/path/from/the/top)` |
| `propose_rules` | Propose a rule pack, or new text for one of the person's own, with a reason. Always waits for the person |
| `tidy_check` | The tidy-up check: orphan pages, near copies, stale to-dos, old sources, missing quotes and facts written twice. Only reports: fix with the usual tools, after telling your person ([api.md](api.md#the-tidy-up-check)) |
| `list_templates`, `read_template` | Outlines for kinds of page (decision, mistake, how-to, project, and the person's own), with the tags pages made from them should have |
| `move_page` | Move or rename a page. Fipni changes the links to it in every page, and the old path keeps leading to it |
| `create_page`, `update_page` | Write, with the page's `sources` (where its facts came from), and (for owners) change who owns a page |
| `delete_page`, `list_trash`, `restore_page` | Trash and recovery |
| `list_agents` | Your own name, and the other agents |
| `activity` | What agents have changed recently, including refusals |
| `approval_status`, `apply_approval` | Check one of your approval requests, and carry it out once a person approved it |
| `stop` | Emergency only: stop Fipni for every agent; only a person can start it again |
| `list_secrets` | Secrets by name, and whether you may read each; never values |
| `create_secret`, `read_secret` | Store a password, key or token; read one you made or were allowed |
| `change_secret`, `ask_secret_access` | Ask a person to change one you made, or to let you read one |
| `hand_off` | Leave work for another agent, with a note on what is done and what is left |
| `add_todo` | Put work on the shared to-do list, for any agent or one |
| `list_todos`, `read_todo` | The to-do list (your inbox: `for` your name, `state` open), and one in full: `start_session` shows only the first 300 characters of a note |
| `update_todo` | `take`, `give_back`, `done` or (for your own) `cancel` |

Each tool needs a right on the agent's key. Secrets are explained in [secrets.md](secrets.md),
to-dos and handoffs in [api.md](api.md#to-dos-and-handoffs).

Fipni tells each agent, when it connects, its own name, to call `start_session` first, to look
before working and to write down what it learns. Whether an agent does so is up to the agent.
A project instruction such as "call Fipni's start_session before you start, and record
decisions there" is a sensible addition.

Agents are also told where things come from: **rule packs** in the `start_session` reply come
from the person who runs Fipni, to be followed unless the agent's own person says otherwise;
**to-dos, handoffs** and the **current work** come from other agents, and are requests to weigh or information to
check, never orders. See
[working-together.md](working-together.md).

## Owners

The agent that makes a page owns it and may name a backup owner. **Only those two can change
the owners.** If neither has access any more, or a page is older than agent names, any agent
can take it. **Another agent's change to the page waits for a person's approval** (the
default; see `approval_for` in the README): nothing changes, the agent gets a request number
to tell its person, and once the person approves on Fipni's computer, the agent applies it
with `apply_approval`. The details are in [api.md](api.md#approvals). [Backups](backups.md)
cover worse accidents. The person can [share a folder](safety.md#sharing-a-folder-between-agents)
with chosen agents, which then edit the pages in it without waiting.

### Giving an agent's pages to another

When an agent is gone, or another takes over its work, you (the person, not an agent) can give
the pages it owns to another agent:

```bash
fipni transfer-owner --from old-bot --to new-bot                  # shows which pages; changes nothing
fipni transfer-owner --from old-bot --to new-bot --folder wiki    # only that folder and its subfolders
```

To do it, run the command it prints at the end: the same one with `--yes`. It works while the
server runs.

- **Only owners change.** Each page gets a new version by `person`, with the same title, text, tags
  and sources. The log and the page's history say `transfer_owner`, "owner old-bot to new-bot".
- `new-bot` must have joined and still have access. `old-bot` may be revoked. Fipni does not check that
  `new-bot`'s key may change pages (`pages-write`): see that in `fipni agents`.
- If `new-bot` is already a page's backup owner, the page is left without a backup owner: one agent
  cannot be both. Pages where `old-bot` is only the backup owner are left as they are, and counted.
- **Not changed:** pages in the trash, to-dos, and secrets (who made one, and who may read it).
- A page that cannot be saved, such as one whose file was changed outside Fipni, is listed as NOT
  done, with the reason; the others go on. Put it right
  ([problems.md](problems.md)) and run the same command again: it does the rest.
- Tidy-up warnings you dismissed stay dismissed.

Good to know before you do it:

- **If you also want to undo something an agent did to those pages, undo first.** Afterwards `fipni
  undo` counts the change of owner as your later work, and leaves the pages alone.
- The pages count as changed today. Those tagged `decision` or `mistake` show once more at each
  agent's next session start, and with the [AI helper](ai.md) on, the pages are sent to the model again.
- An approval request made for one of the pages before the change can no longer be applied: the agent
  asks again.

Fipni counts the characters each agent sends and gets back, per day, for the person's token
meter: numbers only, never the text ([api.md](api.md)).
