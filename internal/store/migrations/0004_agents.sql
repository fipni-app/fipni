ALTER TABLE pages ADD COLUMN owner        TEXT NOT NULL DEFAULT '';
ALTER TABLE pages ADD COLUMN backup_owner TEXT NOT NULL DEFAULT '';
ALTER TABLE pages ADD COLUMN updated_by   TEXT NOT NULL DEFAULT '';

-- Times here are numbers (nanoseconds), so the database can compare them.
CREATE TABLE agents (
	name      TEXT PRIMARY KEY,             -- never reused, even after removal
	key_hash  TEXT NOT NULL DEFAULT '',     -- fingerprint of the key; empty: no key
	created   INTEGER NOT NULL,
	revoked   INTEGER NOT NULL DEFAULT 0,   -- 0: not revoked
	last_seen INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX agents_key ON agents (key_hash) WHERE key_hash <> '';

CREATE TABLE invites (
	code_hash TEXT PRIMARY KEY,             -- fingerprint of the one-time code
	agent     TEXT NOT NULL UNIQUE,         -- one open invite for each agent
	expires   INTEGER NOT NULL
);

CREATE TABLE activity (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	at       INTEGER NOT NULL,
	agent    TEXT NOT NULL,
	action   TEXT NOT NULL,
	page_id  TEXT NOT NULL DEFAULT '',
	path     TEXT NOT NULL DEFAULT '',
	revision INTEGER NOT NULL DEFAULT 0,
	detail   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX activity_agent ON activity (agent, id);
