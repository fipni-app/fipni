-- M7: rule packs. Only a person changes these, with "fipni rules"; no agent
-- route writes them. Built-in packs live in the program, not here.
-- Times here are numbers (nanoseconds), so the database can compare them.

-- The person's own packs.
CREATE TABLE rule_packs (
	name    TEXT PRIMARY KEY,
	text    TEXT NOT NULL,                -- Markdown, given to agents as it is
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL,
	version INTEGER NOT NULL DEFAULT 1
);

-- Which packs are on, and for whom. agent '' means every agent.
CREATE TABLE rule_uses (
	pack  TEXT NOT NULL,
	agent TEXT NOT NULL DEFAULT '',
	since INTEGER NOT NULL,
	PRIMARY KEY (pack, agent)
);
