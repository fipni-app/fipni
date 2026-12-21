-- M8: forwarding addresses. When a page moves, its old path keeps leading to
-- it for reading, until a page in use takes that path. Saved in the same
-- database step that finishes the move.
CREATE TABLE redirects (
	path    TEXT PRIMARY KEY,   -- the old path
	page_id TEXT NOT NULL,      -- the page it leads to, wherever that is now
	since   INTEGER NOT NULL    -- when, in nanoseconds
);
CREATE INDEX redirects_page ON redirects (page_id);
