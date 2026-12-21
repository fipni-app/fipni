-- M5: approvals, the kill switch and the runaway brake.
-- Times here are numbers (nanoseconds), so the database can compare them.

-- A change an agent asked for that needs a person's approval first. Fipni keeps
-- exactly what was asked, so what the person approves is what gets applied.
CREATE TABLE approvals (
	-- AUTOINCREMENT: a number is never reused, so an old number cannot
	-- suddenly point at a new request.
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	agent    TEXT NOT NULL,                 -- who asked; only that agent may apply it
	action   TEXT NOT NULL,                 -- the kind of change, such as "update"
	page_id  TEXT NOT NULL DEFAULT '',
	path     TEXT NOT NULL DEFAULT '',
	revision INTEGER NOT NULL DEFAULT 0,    -- the page revision the change starts from
	change   TEXT NOT NULL DEFAULT '',      -- what was asked, as JSON; emptied once unusable
	reason   TEXT NOT NULL DEFAULT '',      -- why it needs approval
	created  INTEGER NOT NULL,
	expires  INTEGER NOT NULL,
	-- pending, approved, denied, applied, or cancelled (by a restore).
	-- "Expired" is never stored: it is worked out from expires.
	state    TEXT NOT NULL DEFAULT 'pending',
	decided  INTEGER NOT NULL DEFAULT 0     -- when a person approved or denied it
);
CREATE INDEX approvals_state ON approvals (state, agent);

-- Switches that stop agents. Only a person turns one off. agent '' is the kill
-- switch, for every agent; a name stops that one agent (the runaway brake).
CREATE TABLE stops (
	agent TEXT PRIMARY KEY,
	since INTEGER NOT NULL,
	by    TEXT NOT NULL                     -- an agent's name, "person" or "brake"
);

-- The runaway brake counts one agent's changes over the last few minutes.
CREATE INDEX activity_agent_time ON activity (agent, at);
