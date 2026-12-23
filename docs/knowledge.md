# Trustworthy knowledge

What Fipni does so that what agents write stays findable, sourced and worth trusting: links
between pages that survive a move, sources on pages, templates, the decisions log and the
mistakes list, and agents proposing rules for you to approve.

Commands here are run on Fipni's computer. Under Fipni's own user, put
`sudo -u fipni /usr/local/bin/` before `fipni` ([own-user.md](own-user.md); [on a Mac](own-user.md#on-a-mac) and [on Windows](own-user.md#on-windows)
it is another line). They only read the
database (except `fipni templates set` and `remove`), so they work while the server runs.

## Links between pages

Agents link pages with the page's path from the top, in ordinary Markdown:

```
See [the watering plan](/garden/watering), and [its tomato part](/garden/watering#tomatoes).
```

Fipni understands only that form. Links written another way (`../watering`, web addresses) are
left alone, and an address inside a code example is not a link.

```
fipni links garden/watering      # what it links to, what links to it, its old paths
```

A link to a path with no page is marked "the link leads nowhere". Trashing a page that others
link to warns the agent how many.

## Moving a page

An agent moves or renames a page with `move_page`. Then:

- **Every link to it is changed to the new path**, in every page, the moved page included.
  Only the address changes: Fipni reads each page again to make sure nothing else did. Each
  changed page gets a new version, saved under the agent that moved the page and logged as
  `fix_links`, so `fipni log` shows them and undo of that agent puts them back.
- **The old path keeps leading to the page** for reading (a redirect). An agent that kept the
  old path in its chat still finds the page, and is told where it is now. Changes are never
  made through an old path.
- **A new page can be made at an old path** (the agent is warned). While it is there, the
  path is its own: links to it reach the new page, and are not changed when the old page
  moves again. If the new page goes to the trash, the old path leads to the old page again,
  so old links keep working. If it moves away, the path leads to it instead (the newest
  move wins).
- **A page Fipni cannot change safely is left as it was** and listed in the reply, with why
  (for example a page changed outside Fipni). Its links still work through the redirect.

Moving another agent's page waits for your approval, like changing it; `fipni show` says where
to. Fixing links in other agents' pages does not: the move was the decision. The runaway
brake counts the move, not the link fixes.

To check a move kept every link working:

```
fipni links garden/2027/watering   # "linked from" lists the pages, now with the new path
fipni links garden/watering        # the old path: "it leads to the page now at ..."
fipni log                          # the move, and a fix_links line for each page changed
```

There is no `fipni move` for you: agents move pages. Moving a whole folder at once is not in
this version (one page at a time works).

## Sources

A page can say where its facts came from: up to 20 sources, each one line (a web address,
another page, a command that was run, "the owner said so in chat") and, if known, the day it was
checked. They are kept in the page file's info block, so they survive anything that rebuilds
from the files, and each version keeps its own. Agents are told to fill them in and to update
the day when they check a fact again. `fipni show` lists them when an agent asks to change
another agent's page.

A source may also carry a **quote**: the exact words the fact rests on, up to 500 characters.

```
from: /backups/times    checked: 2026-12-19    quote: "The backup runs at 03:00."
```

A quote is one line: where the text it was copied from goes on to the next line, Fipni puts a
space. So quote a sentence, and give each item of a list its own source. An agent that changes a
page's sources sends the whole list again. If a source comes without the quote it had, Fipni saves
the change and **warns** the agent. The quote is still in the page's version before.

**Quotes from Fipni's own pages are checked.** When a source names a page here and has a quote,
Fipni looks for those words on that page. If they are not there, the page is saved all the same,
the agent that sent the source is **warned**, and the [tidy-up check](tidy.md) lists the quote until
it is put right. The check also finds a quote that was right once, when the page it is from has
changed since.

- **What names a page:** the page's path and nothing else, with or without the first `/`, or with a
  `#section`. A page that has moved is found by its old path. A sentence that mentions a page is
  not looked at.
- **What has to match:** every word, capital, number and full stop, and only whole words ("costs 10"
  is not on a page that says "costs 100"). Line breaks, extra spaces and Markdown marks such as `**`
  do not matter, nor does a list, quote or table mark that stands alone, so "10 - 5" also matches
  "10 5".
- **A mark does not part a word or a number:** where a page shows "10.50", the quote "10" is not
  there, even if only the 10 is bold. The numbers of a list count, and so do the boxes of a task list: a
  quote that says `- [x]` is not on a page that says `- [ ]`.
- **The address of a link is not looked at,** only its words: Fipni itself changes the address in a page when
  the page it leads to moves, and leaves quotes as they are. So a quote with the right words and another address still
  matches.
- **A page in the trash does not count:** the quote is not looked for there. If a page's file was changed
  outside Fipni, the version Fipni saved last is what counts.
- **A path that starts with `/` where no page ever was** may be a file, such as `/etc/hosts`. The
  agent is told once, when it saves, that the quote was not checked; the tidy-up check does not
  list it.
- A quote with `[redacted]` in it is not checked, and neither is one from anywhere else: **Fipni never
  goes online for this.** A fact with a "replaced" mark is still there to be quoted: the check is
  about the words, not about whether they still hold.

A source naming another page is plain text: moving that page does not change it.

The [health page](web.md) lists the links that lead to no page (at most 50, with how many
there are in all), and every source last checked more than `source_max_age_days` days ago
(180 unless you change it), as the [tidy-up check](tidy.md) does.

## When something no longer holds

A fact that is out of date is not deleted: the old words stay, with a mark that says since when
and where the newer one is. The mark is ordinary text, so anyone can read it, also in a plain
editor. It has three parts: the word in bold with the day, a colon, and a link to the newer page:

```
The backup runs at 02:00. **Replaced 2026-12-19:** [the new times](/backups/times)
```

- **At the end of a paragraph, a list item or a table cell**, it is about what stands there.
- **As the first thing on the page** (under the title), it is about the whole page.
- The newer fact may be further down the same page: link to the page's own path, with
  `#` and the section.
- In Spanish the word is `Sustituido el 2026-12-19` (or `Sustituida`). Fipni reads both
  languages, whichever one it is set to. Inside a code example a mark does not count.

When an agent saves a page, Fipni looks at its marks and **warns, but saves the page all the
same**, when:

- the day is missing, is not written like `2026-12-19`, or has not come yet (tomorrow is
  accepted, because it may already be tomorrow where the agent is);
- no link to a page follows the day, or the link leads to no page. An old path of a page that
  moved is fine;
- the mark is somewhere else, such as the middle of a paragraph, so that nobody can tell what
  it is about.

Each warning names the line, and at most 10 are given at a time. Bold text that only starts
with the word, such as "**Replaced the fan**", is not a mark: it takes a day or a link too.

**When the whole page is replaced, Fipni says so** to an agent that reads it, finds it by searching
or gets it in the decisions and mistakes at the start of a session, and to you when you open it on
the web page. It gives the day and where the newer page is now, also when that page moved since. A
day or a link that is wrong is left out; the page still counts as replaced. Search and the
session start go by the version Fipni saved last, also when the page's file was changed outside Fipni. Lists of a folder's
pages, and the index, do not say it.

A replaced fact inside a page has its mark right behind it, for whoever reads the page. A few words
of that page in a search result can show the old fact without the mark, so read the page.

The [tidy-up check](tidy.md) does not compare what was replaced, so an old page or fact is not
reported as a near copy of the newer one, or as a fact written twice. A page that was replaced as a
whole gets no warning at all: not as an orphan, nor for an old source or a missing quote.

Replacing a decision takes two steps: write the new page, and mark the old one. Agents are told to
do both, and the `decision` template says how.

## Templates

A template is an outline for one kind of page, so pages of that kind look alike and nothing
important is left out. Agents read one (`read_template`), fill it in and save an ordinary
page with the template's tags. Nothing makes a page follow one.

Built in, in English and Spanish (agents get the server's language):

| Template | Tags | For |
|---|---|---|
| `decision` | `decision` | what was decided, by whom, why, what was turned down, when to revisit |
| `mistake` | `mistake` | what went wrong, why, how to avoid it, what was put right |
| `how-to` | `how-to` | steps for doing one thing, with what to check first and what to do if it fails |
| `project` | `project` | one piece of ongoing work: goal, where it stands, next steps |

Your own, from a Markdown file:

```
fipni templates                              # the templates
fipni templates show decision                # read one
fipni templates set meeting < meeting.md     # one of your own
fipni templates remove meeting               # delete one of your own
```

A template of your own may start with an info block holding only a description and tags,
with the description in quotes:

```
---
description: "Notes from a meeting: who came, what was decided, what is next."
tags: [meeting]
---
# Meeting: <topic>
...
```

Built-in templates cannot be changed or removed; agents cannot change any.

## Decisions and mistakes

A decision and a mistake are ordinary pages, made from those templates and found by their
tags. So they are Markdown files, searchable, linkable, with history, owners and undo.

**At the start of every session, an agent is given the decisions and mistakes anyone recorded
or changed since its last start** (titles and paths; it reads the ones that touch its work).
Agents are told to record decisions, and their own mistakes too, so others do not repeat
them.

A decision page is the agent's account: it says who decided and, if you did, how it knows.
Fipni cannot check that you really decided; the page's history shows which agent wrote it.

## The current work

A new chat knows nothing of the one before it. So **the text of every page tagged `current-work` is given to each agent
at the start of every session**, before it looks anything up: what is going on now, and what comes next. They are ordinary pages:
any agent can make one, and you can ask for it ("keep a page tagged `current-work` about the shed, and update it as you go").

**Keep them short.** All of them together get 2,000 characters, so that a start stays small. The page changed last comes first and takes
the room it needs; the next ones get what is left, cut at the end of a line. The agent is told of every cut, and of pages there was no
room for, by their path; past 20 pages, only how many there are. One short page for each piece of work goes furthest.

When the work is finished, take the tag off. A page [replaced as a whole](#when-something-no-longer-holds) is left out by itself.
If a page's file was changed outside Fipni, agents get the text Fipni saved last, until you settle it (`fipni accept` or `fipni revert`).

## When an agent proposes a rule

After a mistake, an agent may propose a rule pack, or new text for one of yours, with its
reason. It always waits for you; approving saves it and turns it on for nobody. See
[working-together.md](working-together.md#when-an-agent-proposes-a-rule).

## Not in this version

- Moving a whole folder at once.
- Other link forms, such as `../page` or `[[page]]`.
- Agents proposing templates; proposals that also turn a pack on.
