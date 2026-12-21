-- M6: what each agent's key may do, and who invited it.
-- rights is a comma-separated list, such as "pages-read,pages-write". Agents
-- that joined before this version keep everything they could do, plus the
-- secret rights, which do nothing until secrets exist.
ALTER TABLE agents ADD COLUMN rights TEXT NOT NULL
	DEFAULT 'pages-read,pages-write,secret-names,secret-create,secret-read';
ALTER TABLE agents ADD COLUMN invited_by TEXT NOT NULL DEFAULT 'person';

-- An invite carries the rights its key will get.
ALTER TABLE invites ADD COLUMN rights TEXT NOT NULL
	DEFAULT 'pages-read,pages-write,secret-names,secret-create,secret-read';
ALTER TABLE invites ADD COLUMN invited_by TEXT NOT NULL DEFAULT 'person';
