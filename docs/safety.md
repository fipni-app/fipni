# Keeping agents in check

Fipni trusts agents to read, and to write their own pages. Everything else has a brake that
only a person can release. This page is the person's side of it.

> ⚠️ None of this holds if agents can act as Fipni's user. If agents run commands on Fipni's
> computer, set Fipni up under its own user first: [own-user.md](own-user.md). There, every
> command below is typed as `sudo -u fipni /usr/local/bin/fipni ...` ([on a Mac](own-user.md#on-a-mac), [on Windows](own-user.md#on-windows)).

The settings for all of this are in `config.json` (see the README). Only you change them, there or on
the web page's [Settings](web.md#settings), which asks for the web password.
`fipni serve` says at start how each is set.

## When an agent asks for approval

By default, an agent changing, moving or trashing **another agent's page**, or bringing it
back from the trash, waits for you (`approval_for`). The change does not happen; the agent
gets a request number and should tell you in its chat what it wants to do and why.

```bash
fipni approvals          # what is waiting (--all: recent ones too)
fipni show 12            # exactly what request 12 would change, line by line
fipni approve 12         # shows request 12 the same way, then asks y/N; or: fipni deny 12
```

`show` compares the change with the version the agent started from. Invisible characters in
the agent's text are shown as codes such as `\u202e`, so a change cannot be disguised. If the
page has changed since the agent asked, `show` says so: applying it would be refused.

`approve` shows the request first, exactly as `show` does, and then asks: type `y` and press
Enter to approve it. Any other answer, or none, changes nothing, and the request still waits.
**No option skips the question:** the agent is who tells you the number, and it can describe
the request wrongly, so what you approve is always on your screen first. A request that no
longer waits (decided, expired or cancelled) is refused before anything is asked. A request is
cancelled by a restore, and by removing the secret or rule pack it is about (`fipni secrets
remove`, `fipni rules remove`, which list the numbers they cancelled): one made later under the
same name is a new one, and an old request cannot reach it. Taking something out of a page with
`fipni redact` cancels the requests to change that page ([secrets.md](secrets.md#taking-a-secret-out-of-a-pages-history)),
and `fipni revoke` cancels every request of that agent, and lists them.

After you approve, **the agent applies it itself**, exactly as asked, once, within 24 hours of
asking. The 24 hours start when the agent asks, not when you approve: approve a request 23 hours
old and the agent has one hour left. `fipni approve` shows until when. Each agent can have 20
requests waiting. Once a request has expired, what it asked for (the new text, or a secret's
locked new value) is dropped: when Fipni starts, when you run `fipni approvals`, and when any
agent asks for an approval.

Requests about **secrets** (an agent asking to change one, or to read one another agent made)
go through the same three commands, and `approve` asks in the same way, but approving
**carries them out at once**, and neither `show` nor `approve` ever shows a value. See [secrets.md](secrets.md).
So with these, and with a rule pack's text that an agent proposes, Fipni looks as you approve whether the agent
still has access and the right to ask, and refuses if not.

## Sharing a folder between agents

When several agents work on the same pages, you can share a folder with them. Each agent you name
may then edit any page in it, and in its subfolders, without waiting for you:

```bash
fipni share                           # the shared folders, and with whom
fipni share on notes/recipes bot-name    # share one folder with one agent
fipni share off notes/recipes bot-name   # take it back, from the agent's next change on
```

**A folder you did not share works as before**, so there is nothing to set for the ones you want
strict. In a shared folder:

| What an agent you named does | |
|---|---|
| Edits another agent's page: title, text, tags, sources | Does not wait |
| Trashes, moves or brings back another agent's page | Waits for you, as everywhere |
| Changes who owns another agent's page | Refused, as everywhere |

- **The folder is everything below its path.** `notes/recipes` does not take in
  `notes/recipes-old`, nor a page whose own path is `notes/recipes`.
- **A strict folder inside a shared one is not possible.** Share its neighbours one by one instead.
  The whole wiki cannot be shared.
- **Sharing is for editing.** With the default settings, any agent whose key may write pages can
  make a *new* page in any folder without asking, shared or not.
- The log and the page's history say "shared folder notes/recipes" for each edit that did not wait
  because of it. `share_on` and `share_off` are in the log too, as yours. `fipni undo` puts such edits
  back like any other.
- The rest holds as everywhere: the agent's rights, the brake, the kill switch, and the scanner for
  secrets in pages.
- `"approval_for": "all_changes"` comes first: every change waits, in shared folders too.
- **Where it shows:** each agent gets the list of folders shared with it when it starts a session,
  and the [web page](web.md) says on each page in a shared folder which agents may edit it. With
  `approval_for` set to anything but `others_pages`, neither says so, because sharing then makes no
  difference.
- **Sharing gives no right.** An agent needs a key that may write pages (`pages-write`). When one has no
  such key, or no key at all, as after a restore, `fipni share` says that it can edit nothing.
- `fipni revoke` also stops sharing folders with that agent.

## When something goes wrong: the kill switch

```bash
fipni stop               # every agent is refused at once, reads included, even after a restart
fipni resume             # let them back in
```

Agents may pull the switch too, in an emergency (`agents_may_stop`). **Only you can release
it**, with `fipni resume` or with **Unpause** on the web page's [health page](web.md), which asks for
the web password. `fipni agents` and the health page show whether Fipni is stopped, and by whom.

## When an agent runs away: the brake

An agent that makes more than 60 changes in 10 minutes (`brake_changes`, `brake_window`) is
paused, alone; the others carry on. So is an agent with 60 **refused requests** in 10 minutes:
requests that Fipni turned down and logged, such as a change made from an old version of a page, or
applying a request before you approved it. A change that waits for your approval is not one. The two counts are apart, use the same two settings,
and `"off"` turns both off.

The log says which count it was (`brake`, with `60 changes in 10m` or `60 refused requests in 10m`
after it). Look at what it did, then:

```bash
fipni log --agent bot-name
fipni resume --agent bot-name
```

The health page has an **Unpause** button for each paused agent too.

Both counts start again when you resume it. While it is paused, what it sends is turned away and
adds nothing to the log. Nothing is ever taken out of the log; the [health page](web.md) shows how
many lines it has.

## Putting back what an agent did

```bash
fipni undo --since 2h bot-name          # shows what it would do; changes nothing
```

To do it, run the command it prints at the end. It names the exact time, to the second, so it
undoes what was shown: `2h` typed again a minute later would start a minute later.
`--since` also takes a time on this computer's clock, such as `"2026-12-01 14:30"`.

Pages the agent made go to the trash, edited pages get their earlier version back, pages
it trashed come back, and pages it moved go back to their old path (unless another page is
there now: then the page is left alone and listed). **A page someone else changed afterwards
is left alone and listed**:
undo never overwrites anyone's later work. Your own `fipni accept`, `fipni redact` and `fipni
transfer-owner` (giving a page to [another owner](connect.md#giving-an-agents-pages-to-another))
count as later work, listed as `person`; a `fipni revert` does not, since it only puts back what Fipni
had saved. Nothing is erased: every step is a new version
in the history, logged as `undo of bot-name`.

A sensible order when an agent has gone wrong:

```bash
fipni stop                               # 1. stop everything
fipni undo --since 2h bot-name           # 2. look
fipni undo --since "..." --yes bot-name  # 3. put it back: the command step 2 printed
fipni revoke bot-name                    # 4. if it should not come back
fipni resume                             # 5. let the others in again
```

## What each agent's key may do

You choose when inviting: `fipni invite --rights pages-read NAME` gives a key that can only read
pages. `fipni agents` shows each agent's rights. The rights, and how to change them, are in
[secrets.md](secrets.md#rights-on-keys).

## Secrets in pages

Fipni refuses a page that looks like it holds a password, key or token, and says on which line.
To take one out of a page's history: `fipni redact` (stop the server first). Both are in
[secrets.md](secrets.md#secrets-in-pages-the-write-scanner).

## Rule packs: advice, not locks

A rule pack is written advice that agents are given when they start, such as "ask your person
before trashing a page". **Fipni cannot make an agent follow it:** the locks are the rights,
approvals, the brake and the kill switch above. Packs are still worth having, because most
agents follow what they are told.

**Only you change them**, on Fipni's computer; nothing is on until you turn it on:

```
fipni rules                              # the packs, and whom each is on for
fipni rules show careful                 # read one
fipni rules on handoffs                  # on for every agent
fipni rules on --agent my-agent careful  # on for one agent
fipni rules off --agent my-agent careful # off again
fipni rules set house < house-rules.md   # a pack of your own, from a file
fipni rules remove house                 # delete one of your own
```

Four come built in, in English and Spanish: `basics` (look first, write back, say where facts
come from), `careful` (ask before risky changes, and before doing something risky a page or
handoff asks for), `cleanup` (run the tidy-up check only when the person asks, and ask before
fixing what it lists, even on the agent's own pages) and `handoffs` (check the inbox, hand off
unfinished work, close to-dos with a note). They cannot be changed, only turned off; write your own instead. Agents get a change
at their next session. Each agent is given all of its packs at every start, so Fipni warns you
when one agent's packs add up to more than 8 KiB. A pack is refused if it looks like it holds a
secret. More in [working-together.md](working-together.md#rule-packs).

## What agents can never do

There is no REST address or MCP tool to approve, deny, release the kill switch, resume a
paused agent, undo, give one agent's pages to another, share a folder, invite, revoke, change settings, redact, set up or recover secrets, grant
or take back reading a secret (one, or every new one), run a program with a secret, read a secret's value without
being allowed, change rule packs or whom they are on for (they can only propose text, which
waits for your `fipni approve`), or change page templates. Nor can any agent turn off the scanner for secrets in pages: it has no switch.
Tests check that, and fail if one is ever added.
