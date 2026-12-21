-- M6: secrets. Values are only ever stored locked with age (internal/secrets).
-- Times here are numbers (nanoseconds), so the database can compare them.

-- One row for each secret. Its name is visible to agents; its value is not.
CREATE TABLE secrets (
	name       TEXT PRIMARY KEY,
	creator    TEXT NOT NULL,             -- the agent that made it; it may always read it
	version    INTEGER NOT NULL,          -- goes up with every change of value or readers
	value      BLOB NOT NULL,             -- locked to the creator, the readers and the recovery key
	created    INTEGER NOT NULL,
	updated    INTEGER NOT NULL,
	updated_by TEXT NOT NULL
);

-- Agents a person allowed to read a secret, besides its creator.
CREATE TABLE secret_readers (
	secret  TEXT NOT NULL,
	agent   TEXT NOT NULL,
	granted INTEGER NOT NULL,
	by      TEXT NOT NULL,                -- how: "person", or "approval N"
	PRIMARY KEY (secret, agent)
);

-- Each agent's age identity, made by Fipni. The private half is locked to the
-- unlock key, which is kept out of the database and out of backups.
CREATE TABLE agent_identities (
	agent     TEXT PRIMARY KEY,
	recipient TEXT NOT NULL,              -- the public half: values are locked to it
	identity  BLOB NOT NULL               -- the private half, locked to the unlock key
);
