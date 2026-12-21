-- M12: tidy-up warnings the person dismissed with "fipni tidy dismiss CODE".
-- A warning stays hidden only while what it is about is unchanged: the
-- fingerprints of its pages, or its to-do's version, as they were then. When
-- one changes, the warning shows again. Only a person's command writes here.
CREATE TABLE tidy_dismissed (
	code         TEXT PRIMARY KEY,  -- the warning's code, such as n-4f2a9c1e
	kind         TEXT NOT NULL,     -- orphan, near_copy, stale_todo, old_source, fact_twice
	about        TEXT NOT NULL,     -- what it was about then (paths, or a to-do's number), for people
	fingerprints TEXT NOT NULL,     -- what must stay the same for it to stay hidden
	dismissed    INTEGER NOT NULL   -- when (nanoseconds)
);
