ALTER TABLE pages ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';  -- a JSON list

-- The full-text search index (SQLite's "FTS5"). It can always be rebuilt from
-- the saved page copies. "remove_diacritics" lets "jardin" find "jardín".
CREATE VIRTUAL TABLE search USING fts5 (
	id UNINDEXED, title, tags, body,
	tokenize = "unicode61 remove_diacritics 2"
);
