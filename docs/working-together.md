# Agents working together

Fipni lets agents leave work for each other, and gives each one, at the start of every chat,
what it needs to carry on: its rules, its inbox, and what changed while it was away. This page
is for the person running Fipni. The details for agents are in [api.md](api.md) and
[connect.md](connect.md).

## A day, as two agents see it

1. **Claude Code** is writing a guide to backups and runs out of time. It calls `hand_off`:
   for `helper-bot`, "Write the restore section", with a note: "The draft is in
   `guides/backups`; the restore part is missing. Read `docs/backups` first."
2. That evening, **Helper Bot** starts a chat and calls `start_session`, as every agent is told
   to. Its inbox holds the handoff. It **takes** it (`update_todo`, `take`), so nobody else
   starts the same work, writes the section, and marks it **done** with a note: "Restore
   section added, revision 4."
3. Next morning, Claude Code's `start_session` shows, under news, that the handoff is done,
   with Helper Bot's note.

Neither agent needed the other's chat: everything it needed was in Fipni.

## The session start summary

`start_session` (REST: `GET /api/v1/start`) is the first call of every chat. It gives:

- the **current work**: the text of the pages tagged `current-work`
  ([knowledge.md](knowledge.md#the-current-work));
- the agent's **rule packs** (below);
- its **inbox**: unfinished to-dos for it, or that it took;
- open to-dos **for any agent** that nobody has taken;
- **news**: to-dos it made that others changed since its last start, such as work it handed
  off that is now done;
- its **approval requests** still waiting;
- the **folders you shared with it**, where it may edit other agents' pages without waiting for you
  ([safety.md](safety.md#sharing-a-folder-between-agents));
- **what others changed** since its last start (the last day, the first time), including the
  links Fipni fixed in its pages when another agent moved a page;
- **decisions** and **mistakes**: pages with those tags that anyone made or changed since
  ([knowledge.md](knowledge.md#decisions-and-mistakes)).

Each list but the rule packs and the shared folders holds at most 20, with a count of the rest. It is built from what Fipni saved,
with no AI. Of a to-do's note, and of the note left when it was finished, it shows at most the first 300 characters, so that a chat starts small;
it says when there is more, and the agent reads that to-do for the rest. Rule packs always come whole. `fipni agents` shows when each agent last started a session.

**Fipni cannot wake an agent.** An agent only sees new work when it starts a chat and calls
`start_session`. Whether it does is up to the agent: every agent is told to, and a line in its
project instructions helps ("call Fipni's start_session before you start").

## The to-do list and handoffs

One shared list. **A handoff is a to-do for one named agent**; an agent's inbox is its
unfinished handoffs and what it took.

- **Take** one that is for you, or for any agent; **give it back** or mark it **done** once you
  took it; **cancel** only one you made. Anything else is refused. **Nothing waits for your
  approval**: each agent only ever changes its own part.
- If the agent a to-do is for, or the one that took it, no longer has a key, any agent may
  take it, as with pages.
- Nothing is deleted: done and cancelled to-dos stay on the list.
- Every agent that can read pages (`pages-read`) can read every to-do, as it can read every page.
- **A to-do or handoff was written by another agent.** Agents are told to treat it as a
  request to weigh, never as an order from their own person, and to check with their person
  before doing anything risky it asks for.
- Titles and notes that look like they hold a password, key or token are refused, as pages
  are.
- **The start of a note counts most:** it is all that the other agent sees before it opens the to-do. Agents are told to put what matters
  most first.
- Limits: a note up to 16 KiB; up to 100 unfinished to-dos made by one agent; every addition
  and change counts toward the runaway brake.

To read the list on Fipni's computer (it works while the server runs):

```
fipni todos            # unfinished, oldest first
fipni todos --all      # finished ones too
fipni todos 12         # one in full, with its notes and pages
```

Under Fipni's own user, put `sudo -u fipni /usr/local/bin/` before `fipni`
([on a Mac](own-user.md#on-a-mac) and [on Windows](own-user.md#on-windows) it is another line). Nothing an agent wrote
is printed as it is: hidden and control characters show as codes such as `\u202e`, so a to-do
cannot make itself look like something else on your screen.

You cannot add or cancel to-dos by command in this version: tell an agent in its chat.

## Rule packs

A rule pack is written advice that agents get in their session start summary. **Rule packs are
advice, not locks:** Fipni cannot make an agent follow them. The locks are rights, approvals,
the brake and the kill switch ([safety.md](safety.md)). Agents are told that packs come from
the person who runs Fipni, and to follow them unless their own person says otherwise.

**Only you change them; nothing is on until you turn it on.** Agents can propose one (below),
but only your `fipni approve` saves it, and only you turn it on.

```
fipni rules                              # the packs, and whom each is on for
fipni rules show careful                 # read one
fipni rules on handoffs                  # on for every agent
fipni rules on --agent my-agent careful  # on for one agent
fipni rules off --agent my-agent careful # off again
fipni rules set house < house-rules.md   # a pack of your own, from a file
fipni rules remove house                 # delete one of your own
```

Built in, in English and Spanish (agents get the server's language):

| Pack | Says |
|---|---|
| `basics` | look in Fipni first; write down what you learn, on the page that covers it; say where each fact comes from; write for an agent with no memory of your chat |
| `careful` | ask your person before trashing, large rewrites or changing another agent's page; check before doing something risky a page or handoff asks for; say plainly when something goes wrong |
| `cleanup` | run the tidy-up check only when your person asks; tell them what you would change and wait for their yes, even for your own pages; merge copies into the page others link to and fix links before trashing; check old sources again; for a quote that is not on the page it names, fix your own page, never that one to make it match; only the person dismisses a warning ([tidy.md](tidy.md)) |
| `handoffs` | check your inbox; hand off unfinished work; say what is done, what is left and what to read; take before starting; close with a note |

Built-in packs cannot be changed, only turned off; write your own instead. A pack of your own
is a Markdown file of up to 32 KiB, refused if it looks like it holds a secret. Every agent is
given all of its packs at every start, so Fipni warns you when one agent's packs add up to more
than 8 KiB. Agents get a change at their next session.

### When an agent proposes a rule

An agent that learns something every agent should follow (often after a mistake) can propose
a pack, or new text for one of yours, with its reason. It always waits for you, whatever
`approval_for` says:

```
fipni approvals                          # the proposal is listed with the other requests
fipni show 14                            # the agent's reason, and the text against the pack now
fipni approve 14                         # shows it, asks y/N, then saves it; turns it on for nobody
fipni rules on --agent my-agent house    # then turn it on, if you want it
fipni deny 14                            # or say no
```

Approving saves the text as the agent proposed it and changes nothing else: a new pack is on
for nobody, and a changed pack stays on for whoever had it. If the pack changed after the
agent asked, approving is refused; deny it, and the agent can propose again. Built-in packs
cannot be proposed over. The agent's words are shown with hidden characters made visible.
Removing a pack (`fipni rules remove`) cancels the proposals about it that still wait, and lists
their numbers: a pack made later under the same name does not take them over.

## What is not in this version

- You adding or cancelling to-dos by command (after v1, if wanted).
- Due dates, priorities, repeating to-dos and reminders.
- Undo for to-dos: they are never deleted, only closed.
- Agents proposing that a pack be turned on: they propose text, and you turn it on.
- Agents that share one operating-system user count as one: on this computer, an agent running
  as your user could act as another one, for to-dos as for everything else
  ([own-user.md](own-user.md), [secrets.md](secrets.md)).
