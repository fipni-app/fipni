-- A web name and password for the person, so the web page has a login page
-- that can be bookmarked. The password is kept only as an Argon2id hash
-- (internal/auth/password.go). One row at most: there is one person.
CREATE TABLE web_admin (
	id            INTEGER PRIMARY KEY CHECK (id = 1),
	username      TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	changed       INTEGER NOT NULL     -- when, in nanoseconds
);

-- Recent tries to log in to the web page, for the health page. Only the
-- newest that worked and the newest that did not are kept (store/web.go).
-- username is '' when the name typed was not the person's: it could be a
-- password typed in the wrong box.
CREATE TABLE web_login_events (
	id       INTEGER PRIMARY KEY,
	at       INTEGER NOT NULL,         -- nanoseconds
	username TEXT NOT NULL,
	address  TEXT NOT NULL,            -- the browser's address
	how      TEXT NOT NULL,            -- 'password', 'link' or 'setup'
	outcome  TEXT NOT NULL             -- 'success', 'failed' or 'locked'
);

-- Browser sessions get a number, so one can be ended from the list of
-- signed-in devices without showing its token, and what that list shows. The
-- sessions open now are kept; what is not known about them stays empty.
-- AUTOINCREMENT: a number is never reused, so a Log out button on a list that
-- was opened a while ago cannot end a newer session.
CREATE TABLE web_sessions_new (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	token_hash TEXT NOT NULL UNIQUE,
	expires    INTEGER NOT NULL,
	created    INTEGER NOT NULL DEFAULT 0,
	last_seen  INTEGER NOT NULL DEFAULT 0,
	address    TEXT NOT NULL DEFAULT '',
	browser    TEXT NOT NULL DEFAULT '',
	system     TEXT NOT NULL DEFAULT '',
	how        TEXT NOT NULL DEFAULT 'link'
);
INSERT INTO web_sessions_new (token_hash, expires) SELECT token_hash, expires FROM web_sessions;
DROP TABLE web_sessions;
ALTER TABLE web_sessions_new RENAME TO web_sessions;
