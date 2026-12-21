-- One row for every page, including pages in the trash.
CREATE TABLE pages (
	id         TEXT PRIMARY KEY,
	path       TEXT NOT NULL,
	title      TEXT NOT NULL,
	revision   INTEGER NOT NULL,
	hash       TEXT NOT NULL,             -- SHA-256 fingerprint of the page file
	created    TEXT NOT NULL,
	updated    TEXT NOT NULL,
	deleted_at TEXT NOT NULL DEFAULT ''   -- empty means not in the trash
);

-- Two pages in use cannot share a path. Trashed pages do not count.
CREATE UNIQUE INDEX pages_live_path ON pages (path) WHERE deleted_at = '';

-- "Note first": a change that has been started and not yet finished.
CREATE TABLE intents (
	page_id TEXT PRIMARY KEY,
	path    TEXT NOT NULL,
	detail  TEXT NOT NULL                 -- the whole intended change, as JSON
);
