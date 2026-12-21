-- M11: the optional AI helper's numbers for each page, made from its text.
-- They can always be made again from the pages, so losing them loses nothing.
-- A row counts only while its page is in use, its file still has the same
-- fingerprint, and the model is the one in use.
CREATE TABLE ai_vectors (
	page_id TEXT PRIMARY KEY,
	hash    TEXT NOT NULL,      -- the page file's fingerprint when it was read
	model   TEXT NOT NULL,      -- the model and its prefixes (ai.Client.Model)
	numbers BLOB NOT NULL,      -- 32-bit numbers, little-endian, of length 1
	sent    INTEGER NOT NULL,   -- characters sent to the model
	total   INTEGER NOT NULL,   -- characters in the page's text: more than sent
	                            -- means only its beginning was counted
	made    INTEGER NOT NULL    -- when (nanoseconds)
);
