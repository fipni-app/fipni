# The tidy-up check

Over time a knowledge base gathers mess: a page written twice, a fact copied onto two pages
that will one day disagree, a line an import put on every page, a page nothing leads to, a to-do nobody finished, a source nobody
has checked in years, a quote that its page does not say. The tidy-up check finds these and lists them. **It only reports: it
never changes, moves or trashes a page or a to-do.** Fixing is up to you and the agents.

It runs only when someone asks: when you open the [health page](web.md), when you run
`fipni tidy`, or when an agent asks for it (`tidy_check` over MCP, `GET /api/v1/tidy` over
REST: [api.md](api.md#the-tidy-up-check)). There is no schedule. All three give the same
warnings.

## What it finds

| Warning | What it means | What usually fixes it |
|---|---|---|
| **Orphan page** | No other page links to it, by its path or an old path. A link from the page to itself, or from the trash, does not count | A link to it from the page that covers its topic, or trashing it if it is no longer needed. A top page, such as a hand-written index of other pages, is an orphan by nature: dismiss it |
| **Near copy** | Two pages that share half or more of their 3-word runs (groups of three words in a row): most likely one page written twice | Keep the page others link to, add to it what only the other has, fix the links to the other, then trash it |
| **Stale to-do** | Unfinished (open, or taken by an agent) and not changed for more than `todo_stale_days` days (30 unless you change it) | Finishing it, giving it back, or cancelling it: only the agent that made a to-do can cancel it |
| **Old source** | A source on a page last checked more than `source_max_age_days` days ago (180 unless you change it). Sources with no date are not counted | Checking the fact again, then updating the source's `checked` date, or fixing the page if the fact has changed |
| **Missing quote** | A source names a Fipni page and quotes it, but those words are not, or no longer, on that page, or the page is in the trash ([knowledge.md](knowledge.md#sources) says what has to match). Quotes from anywhere else are not checked | Reading the page it names: copying the exact words or, if the page no longer says it, checking whether the fact still holds |
| **Fact written twice** | A sentence on 2 to 4 pages, the same or nearly: 7 or more words in 10 in common, for sentences of 8 or more words outside code, headings and comments. One warning for each fact, naming every page it is on | Keeping the fact on one page and linking to it from the others, so they cannot disagree later |
| **Line on 5 or more pages** | The same sentence, or nearly, on 5 pages or more: most likely boilerplate, such as a banner an import put on every page. One warning for each line, naming 3 of its pages and how many in all | Nothing, if it is meant to be there: dismiss it. If it is a fact, keep it on one page and link to it |

Each list shows at most 50, oldest or closest first, and says how many there are in all.

**A folder of orphans is one line.** When a folder holds 10 or more orphan pages, and they are
at least half its pages, it is listed once, with how many of its pages are orphans and 3 of
them, rather than a line for each page. Its subfolders' pages count with its own, and the line
goes to the highest folder that qualifies: an import split into `import/a/` (6 pages) and
`import/b/` (7) is one line for `import/`. Pages at the top, in no folder, are always a line
each. Folder lines come first, the most orphans first, then the pages alone; a folder line
counts as one of the 50.

- The cut-offs (half the 3-word runs for a near copy, 7 words in 10 for a fact) were measured
  on real and made-up pages before they were chosen, and are fixed, not settings. In that
  measure, two pages made from the same [template](knowledge.md#templates) scored far below
  the cut-off.
- Two pages that share an outline and differ in at most 4 words on each side, such as two
  topic `*-start-here` pages, are not listed as near copies, by words or by the AI helper's
  meaning, as long as each of those words is the page's topic: it is in that page's title, its
  first heading or the last part of its path. Pages that share no word at all, such as two
  empty pages, share no outline. A sentence that appears only on such pages is not listed as a
  fact written twice. A real
  copy, a copy in which a fact was then changed (such as `02:00` to `03:00`), and a fact copied
  onto two otherwise different pages, are still listed.
- **The same fact written in other words is not found.** The check compares words, not
  meaning.
- With the [AI helper](ai.md) on, pages it finds alike by meaning are added to the near copies,
  marked as such. Facts written twice are found by words only, helper on or off.
- Slightly different wordings of one fact are one warning, when each is alike to at least one
  of the others. `fipni tidy` shows each wording (at most 4) and how alike the least alike pair
  of them is.
- A fact, or a line, whose pages are all near copies of each other by words is not listed:
  they share most sentences anyway. That holds even when you dismissed the near copy.
- **A page [replaced as a whole](knowledge.md#when-something-no-longer-holds) gets no warnings.** It is
  kept to be read, not to be kept up: it is never an orphan, and its sources and quotes are not checked.
  It does not count among a folder's pages either, so "12 of its 12 pages are orphans" speaks only of
  pages that still hold. Its links do count, so the newer page it leads to is no orphan. Take the mark
  away, and its warnings are back; one you had dismissed stays dismissed, except a near copy:
  that shows again after any edit of one of its pages, and the mark is one.
- A replaced fact on a page that still holds is not compared: it is meant to look like the newer one.
  Its page is still checked for everything else.

## Running it

On Fipni's computer, as the user Fipni runs as (with [its own user](own-user.md), put
`sudo -u fipni /usr/local/bin/` in front of `fipni`; [on a Mac](own-user.md#on-a-mac) and [on Windows](own-user.md#on-windows) it is another line):

```bash
fipni tidy                 # at most 50 of each kind
fipni tidy --all           # every warning, and every page of each folder of orphans
fipni tidy --kind orphan   # one kind only: orphan, near_copy, stale_todo, old_source,
                          # missing_quote, fact_twice or boilerplate
```

The two options can be used together. The health page and the agents' check always show at
most 50 of each kind; where a list is cut, it says how many more there are and that `fipni
tidy --all` shows them.

It works while the server runs, and changes nothing. It prints something like this (made-up
pages):

```text
The tidy-up check. It only reports: nothing was changed.

Orphan pages, which no other page links to (83: 1 folder(s), one line each, and 3 page(s) alone), folders first:
  o-0b3c9e51  folder "import/": 80 of its 80 pages are orphans, such as "import/page-001", "import/page-002" and "import/page-003"
  o-36ec704a  "howto/restart-backups"  (changed 2026-12-09 16:35)
  o-200bc196  "notes/backup-restart-copy"  (changed 2026-12-09 16:35)
  o-3fd55cf0  "index-of-hosts"  (changed 2026-12-09 16:35)

Near copies (1), closest first:
  n-608ef682  "howto/restart-backups" and "notes/backup-restart-copy"  (0.829 of their 3-word runs in common)

Stale to-dos, unfinished with no change for more than 30 days (1), oldest first:
  t-0f99b04f  #1 "Replace the old NAS disk"  (open, 40 days)

Old sources, checked more than 180 days ago (1), oldest first:
  s-9ac27d3f  "hosts/nas": "the router admin page"  (checked 2020-01-01, 2534 days ago)

Quotes that are not on the Fipni page they name (1), by page:
  q-4c1d77e0  "hosts/nas", from "/schedule/nightly": "The weekly backup starts at three."

Facts written twice, on 2 to 4 pages (1), closest first:
  f-f82b3947  on 2 pages, "hosts/nas" and "schedule/nightly"; the same words:
      "The NAS wakes from sleep every night at two to run the weekly backup of the laptop."

Lines on 5 or more pages, likely boilerplate (1), most pages first:
  b-5d0e81c7  on 93 pages, such as "guides/backups", "guides/router" and "import/page-001":
      "This page was brought in from the old wiki and may be out of date."
```

Each warning has a **code**: a letter for the kind (`o` orphan page or folder, `n` near copy,
`t` stale to-do, `s` old source, `q` missing quote, `f` fact written twice, `b` a line on 5 or more pages) and 8
more characters. A warning keeps its code from one run to the next, and when a page moves. Text that agents wrote (titles, sources,
sentences) is shown in quotes, so it cannot play tricks with your terminal.

The tidy-up check reads Fipni's saved copy of each page: for agents, on the health page and with `fipni tidy`
alike. A page file changed by hand, outside Fipni, is what the start-up check and `fipni check` report
([problems.md](problems.md)); what was changed counts here once you have accepted it.

## Dismissing a warning

Some warnings are fine: a top page that nothing should link to, two pages that rightly say
the same thing. Hide one with its code:

```bash
fipni tidy dismiss o-3fd55cf0      # hide it
fipni tidy undismiss o-3fd55cf0    # show it again
fipni tidy dismiss o-3fd55cf0 n-91c2e07b s-5a4410de    # hide several at once
```

Both take as many codes as you like. Fipni looks all of them up first: **if one is wrong, nothing is
changed**, for the good ones either, and the answer names every wrong one. Take those out, or put
them right, and run the command again.

- A dismissed warning stays hidden **only while nothing it is about changes**. When one of its
  pages, or its to-do, changes, it shows again, with the same code: the change may have made
  it a real problem. Dismiss it again if it is still fine. Giving a page to another owner with `fipni
  transfer-owner` ([connect.md](connect.md#giving-an-agents-pages-to-another)) is not such a change.
- **A fact written twice follows its words, not its pages.** Other edits of its pages do not
  bring it back, so a page that gets a line every day stays quiet. It shows again when the
  words of the fact change on one of its pages (one now says 05:00 and the other 02:00), when
  another page starts saying it, or when one of 3 or 4 pages stops. It then often has the same
  code, but not always. If the pages disagreed and now all say what most of them said, it stays
  hidden: nothing is left to settle. A change of only capitals, punctuation or the order of the
  words does not normally bring it back, as the check compares which words a sentence has.
- **A missing quote follows its own words:** it shows again only when the quote, or where it says
  it is from, changes. Other edits, of its page or of the page it names, do not bring it back. If
  the words come back to that page and are lost again later, it is still hidden: undismiss it to
  see it again.
- **An old source follows itself, not its page:** it shows again only when where it is from, the day
  it was checked, or its quote changes. Other edits of the page do not bring it back. A source that is
  checked again leaves the list, as it is no longer old; when the new day is too old as well, it shows
  again, because what you dismissed was the earlier check. If a page names the same place in several
  sources, they have one code, and dismissing it hides them all; when one of them changes, only that
  one shows again.
- **A line on 5 or more pages comes back after no change at all:** once dismissed, it stays
  hidden until you undismiss it, whatever pages gain or lose the line. An import's banner then
  stays quiet while you work through the pages.
- **So is a folder of orphans:** dismissed, it hides every orphan in the folder and its
  subfolders, later ones too, until you undismiss it. Dismissing one page of a folder alone
  takes it out first: the folder's line then says 79 of 80.
- **And so is an orphan page:** editing a page does not make it less of an orphan, so it stays
  hidden until you undismiss it. If another page links to it later, it is no orphan any more,
  and comes back only if it becomes one again and you undismiss it.

| Warning | Stays hidden until |
|---|---|
| an orphan page | you undismiss it |
| a folder of orphans | you undismiss it; it hides the folder's orphans, later ones too |
| a fact written twice | its words change on one of its pages, or the pages that say it are no longer the same |
| a missing quote | the quote, or where it says it is from, changes |
| a line on 5 or more pages | you undismiss it, whatever pages gain or lose the line |
| an old source | the source itself changes: where it is from, the day it was checked, or its quote |
| a near copy, a stale to-do | one of its pages, or its to-do, changes |
- Capitals and spaces in the code do not matter. Dismissing a warning twice saves nothing the
  second time, and is not a wrong code; nor is the same code given twice in one command, which
  counts once. A code no warning has is refused, and so is undismissing one that is not dismissed.
- `fipni tidy`, the health page and the agents' check leave dismissed warnings out, and say how
  many are hidden. Agents see only that number: never the codes.
- Each dismiss and undismiss is in the activity log (`fipni log`), as `person`: one line for each
  code.

### Facts dismissed before 2026-12-19

Until then, any edit of one of its pages brought back a dismissed fact. Your dismissals are
kept, and there is nothing to do:

- **Said in the same words on every page:** the new rule holds at once. One that came back only
  because of other edits is hidden again.
- **Said in several wordings:** it comes back once more, at the next edit of one of its pages.
  Dismiss it again, and the new rule holds. What was saved does not tell which page said which.

### Old sources dismissed before 2026-12-20

Until then, any edit of its page brought back a dismissed old source too. Your dismissals are kept,
and there is nothing to do: each holds until the next edit of its page, and then the warning shows
once more. Dismiss it again, and the new rule holds. What was saved does not tell which day the
source was checked then.

### Dismissals made before 2026-12-14

Before that day, a fact written twice was one warning for each pair of pages that shared it, so a
banner on 93 pages made 4,278 warnings. **Those dismissals no longer match anything:** each
fact now shows once, as one warning with a new code. Dismiss it again if it is still fine.
The old dismissals stay in the database, unused and harmless; `fipni tidy undismiss CODE`
still removes one, with its old code.

**Orphan pages carry over:** their codes have not changed, and a dismissed orphan is now
matched by its code alone. So an orphan you dismissed before then, which came back because its
page was edited, is hidden again.

**Only you can dismiss.** No REST address or MCP tool does it. On the health page, while you
are logged in, each warning has a **Dismiss** button: it hides that warning the same way as
`fipni tidy dismiss`. Viewing the web page still changes nothing.

## Fixing what it finds

The check never fixes anything, and you have no command to edit a page's text: you ask an
agent.
The built-in rule pack `cleanup` tells agents how to work through the warnings: run the
check only when you ask, read the pages, tell you what they would change and why, and wait
for your yes, even for their own pages. Turn it on for every agent, or for one:

```bash
fipni rules on cleanup
fipni rules on --agent my-agent cleanup
```

More on rule packs in [working-together.md](working-together.md#rule-packs). Agents fix with
the usual tools, under the usual rules: changing or trashing another agent's page waits for
your `fipni approve` ([safety.md](safety.md)). For a stale to-do that belongs to an agent which
is gone, there is no command for you to cancel it in this version: dismiss it.

## Settings

Two settings in `config.json`, both asked by the [setup wizard](setup.md) and on the web
page's [Settings](web.md#settings):

- `todo_stale_days` (30, at most 36500): when an unfinished to-do counts as stale.
- `source_max_age_days` (180): when a source counts as old.

The cut-offs for near copies and facts are not settings.

## What it does not do

- Change, move or trash anything, or send anything anywhere. With the AI helper on, it uses
  the numbers the helper already saved and never asks the model.
- Run by itself: there is no schedule.
- Look at the trash, old versions of pages, or secrets.
- Find the same fact written in other words.
