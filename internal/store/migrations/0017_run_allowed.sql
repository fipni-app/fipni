-- M13: "fipni run" hands a secret to a program only once a person has allowed
-- that, for this one secret, with "fipni secrets allow-run NAME". No agent
-- route writes it.
--
-- It is a column of the secret's own row on purpose: it goes when the secret
-- is removed, and a new secret under an old name starts without it. 0 means
-- not allowed; otherwise it is when the person allowed it, in nanoseconds
-- like the other times here.
ALTER TABLE secrets ADD COLUMN run_allowed INTEGER NOT NULL DEFAULT 0;
