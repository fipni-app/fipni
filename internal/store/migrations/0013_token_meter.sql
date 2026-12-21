-- M9: the token meter. How many characters each agent sent to Fipni and got
-- back, per day: only counts, never text. Tokens are estimated from these
-- when shown, so the counts stay exact.
CREATE TABLE token_meter (
	agent     TEXT NOT NULL,
	day       TEXT NOT NULL,               -- YYYY-MM-DD, on this computer's clock
	chars_in  INTEGER NOT NULL DEFAULT 0,  -- in what the agent sent
	chars_out INTEGER NOT NULL DEFAULT 0,  -- in what Fipni sent back
	PRIMARY KEY (agent, day)
);
