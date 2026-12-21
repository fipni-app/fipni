# Changelog

All notable changes to Fipni are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

Nothing is released yet. Each day below is when its changes landed on `main`, newest day
first; within a day, in the order they were made.

### 2026-12-21

- Docs: how to connect OpenCode over MCP or REST, a short rule of thumb for REST versus
  MCP, this changelog, the roadmap, and a note on how Fipni is built.
- Health page: a Dismiss button on each tidy-up warning, for the signed-in person.
- Tidy-up check: quieter defaults, so two sibling starter pages that only share an outline
  are less often listed as near copies or as a fact written twice. The words that differ
  must be each page's topic, so a copy in which a fact was later changed is still listed.
- Web page: a Log out button that ends the browser session, and a read-only search box
  that finds pages by words and, when the AI helper is on, by meaning.
- Web page: a folder list on the left, breadcrumbs, a light or dark theme button that needs
  no scripts, a refreshed look, and a screenshot of it in the README, made from a demo wiki.
- Web page: the footer and the hint from `fipni web` no longer say the page changes nothing,
  since Dismiss, Log out and the theme button each change one thing; they now say that
  viewing shows pages without editing them. The README screenshot is made again to match.
- Web page: fixes from two fresh-eyes reviews. Dismiss, Log out and the theme button now
  work in real browsers: the page asked them to hide where its own forms came from, and every
  click was refused. Search snippets highlight the matching words instead of showing `**`,
  and a failed search by meaning no longer also says nothing is close. A moved page's
  breadcrumbs and folder list show where it is now, and its history and versions keep them.
  The theme button never leads back to a "not allowed" page, a Dismiss of a warning about
  long paths with letters such as `ñ` is no longer refused as too big, and a Menu closed on a
  narrow screen can be opened again after the window is widened. Pages for
  someone not logged in no longer work out breadcrumbs from the address.
- Tidy-up check: sibling starter pages are kept out of the AI helper's near copies too, and
  two pages that share no word, such as two empty pages, are never taken for siblings.
  Dismiss on the health page saves exactly the warning it checked.
- Token meter: counts are added up in memory and saved once a minute and when Fipni stops,
  instead of a write to disk at the end of every request; the web page includes the counts
  not saved yet. A crash or a power cut can lose the last minute's counts.
- Token meter: the web page and the docs say why an agent on MCP can look many times heavier
  than one on REST: the meter also counts MCP's own traffic, such as the list of tools and
  each answer sent twice, which an app need not give its model.
- AI helper: one page the model refuses no longer holds up the others. After a failed batch,
  its pages are sent one at a time; a refused page is named in Fipni's messages and waits
  until its text changes or Fipni restarts.
- `fipni serve` no longer mentions an old shared `token` file from before per-agent keys.
- AI helper: only a model server that turns a page's text down (400, 413 or 422) leaves the
  page out. A page that meets a busy server or another error is tried again later, and the
  error shows on the health page. A page long enough to fill a batch by itself is left out
  too when it is refused, so the older pages behind it are sent. When saving one page
  fails, the pages saved before it still count on the health page.
- Token meter: each backup saves the counts not saved yet first, so it holds them. When
  Fipni stops, the meter is saved after the last running requests finish, and a failure to
  close the data folder is logged.
- Docs: a Spanish typo in the API guide.
- GitHub Actions: the checks run on macOS at every push to `main`, as on Linux, and a new
  Windows workflow runs `go vet` and the tests at the same times.
- Windows: when a folder appears at `fipni join --save` while the code is pasted, the words
  say it is a folder and that the code was not used, as on Linux and macOS. The setup tests
  use full paths that Windows takes.

### 2026-12-20

- Initial public preview of Fipni: a single-binary shared memory for AI agents, with REST
  and MCP, backups and restore, key-based access and approvals, an encrypted
  secrets vault, a read-only web and health UI, optional local AI search, tidy-up checks,
  and English and Spanish docs.
