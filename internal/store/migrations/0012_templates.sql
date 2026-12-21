-- M8: the person's own page templates. Only a person changes these, with
-- "fipni templates"; no agent route writes them. Built-in templates live in
-- the program, not here. Times are numbers (nanoseconds).
CREATE TABLE templates (
	name    TEXT PRIMARY KEY,
	text    TEXT NOT NULL,                -- an optional info block, then Markdown
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL,
	version INTEGER NOT NULL DEFAULT 1
);
