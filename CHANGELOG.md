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

### 2026-12-20

- Initial public preview of Fipni: a single-binary shared memory for AI agents, with REST
  and MCP, backups and restore, key-based access and approvals, an encrypted
  secrets vault, a read-only web and health UI, optional local AI search, tidy-up checks,
  and English and Spanish docs.
