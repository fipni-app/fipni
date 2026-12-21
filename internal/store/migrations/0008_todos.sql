-- M7: the shared to-do list. A handoff is a to-do addressed to one agent.
-- Times here are numbers (nanoseconds), so the database can compare them.
CREATE TABLE todos (
	-- AUTOINCREMENT: a number is never reused, so an old number cannot
	-- suddenly point at a new to-do.
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	title      TEXT NOT NULL,
	note       TEXT NOT NULL DEFAULT '',      -- what it is about; for a handoff, where things stand
	pages      TEXT NOT NULL DEFAULT '[]',    -- permanent IDs of the pages it is about, as JSON
	created_by TEXT NOT NULL,                 -- only this agent may cancel it
	for_agent  TEXT NOT NULL DEFAULT '',      -- who should do it; '' means any agent
	-- open, taken, done or cancelled
	state      TEXT NOT NULL DEFAULT 'open',
	taken_by   TEXT NOT NULL DEFAULT '',      -- who took it, or finished it
	reply      TEXT NOT NULL DEFAULT '',      -- the note left with the latest change
	created    INTEGER NOT NULL,
	updated    INTEGER NOT NULL,
	updated_by TEXT NOT NULL,
	-- goes up with every change, so two agents changing it at once cannot both win
	version    INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX todos_for ON todos (for_agent, state);
CREATE INDEX todos_created_by ON todos (created_by, state);
