-- M9: the person's read-only web page. "fipni web" makes a one-time login
-- code; using it gives that browser a session. Only fingerprints (SHA-256)
-- are kept, as for agent keys. Times are numbers (nanoseconds).
CREATE TABLE web_logins (
	code_hash TEXT PRIMARY KEY,
	expires   INTEGER NOT NULL
);
CREATE TABLE web_sessions (
	token_hash TEXT PRIMARY KEY,
	expires    INTEGER NOT NULL
);
