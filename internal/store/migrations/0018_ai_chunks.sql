-- Whole pages count by meaning: each page is cut into pieces ("chunks"), each
-- with its own numbers. The old rows were made from at most a page's first
-- 16,000 characters, so they go; every page then waits, and the AI helper's
-- worker makes it again by itself. They can always be made again from the
-- pages, so losing them loses nothing.
DROP TABLE ai_vectors;
CREATE TABLE ai_vectors (
	page_id    TEXT PRIMARY KEY,
	hash       TEXT NOT NULL,     -- the page file's fingerprint when it was read
	model      TEXT NOT NULL,     -- the model and its prefixes (ai.Client.Model)
	numbers    BLOB NOT NULL,     -- the whole page: the average of its chunks;
	                              -- 32-bit numbers, little-endian, of length 1
	chunks     INTEGER NOT NULL,  -- how many chunks it has
	characters INTEGER NOT NULL,  -- characters in its title and text
	made       INTEGER NOT NULL   -- when (nanoseconds)
);
-- A chunk holds positions, never the page's words: "fipni redact" cleans a page
-- without looking here, so no words may stay here. A chunk counts only while
-- its page's row in ai_vectors does; the two are always saved together.
CREATE TABLE ai_chunks (
	page_id     TEXT NOT NULL,
	chunk_index INTEGER NOT NULL, -- 0, 1, 2...
	start_at    INTEGER NOT NULL, -- where its own text starts in the page's text (bytes)
	end_at      INTEGER NOT NULL, -- and ends
	heading_at  INTEGER NOT NULL, -- where its nearest heading starts; -1: none
	numbers     BLOB NOT NULL,    -- as in ai_vectors, for this chunk alone
	PRIMARY KEY (page_id, chunk_index)
);
