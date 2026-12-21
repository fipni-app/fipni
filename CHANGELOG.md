# Changelog

All notable changes to Fipni are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Added

- Initial public preview of Fipni: a single-binary shared memory for AI agents, with REST
  and MCP, backups and restore, key-based access and approvals, an encrypted
  secrets vault, a read-only web and health UI, optional local AI search, tidy-up checks,
  and English and Spanish docs.
- Docs: how to connect OpenCode over MCP or REST, a short rule of thumb for REST versus
  MCP, this changelog, the roadmap, and a note on how Fipni is built.
- Health page: a Dismiss button on each tidy-up warning, for the signed-in person.
- Web page: a Log out button that ends the browser session, and a read-only search box
  that finds pages by words and, when the AI helper is on, by meaning.
- Tidy-up check: quieter defaults, so two sibling starter pages that only share an outline
  are less often listed as near copies or as a fact written twice.
- Web page: a folder list on the left, breadcrumbs, a light or dark theme button that needs
  no scripts, and a refreshed look.
