-- Agents a person gave automatic access to new secrets, with
-- "fipni secrets auto-grant": every secret made from then on is locked to them
-- too, from the moment it is saved. In secret_readers, "by" is then "auto".
-- Only a person's command writes here; no agent route does.
CREATE TABLE auto_readers (
	agent TEXT PRIMARY KEY,
	since INTEGER NOT NULL     -- when, in nanoseconds
);
