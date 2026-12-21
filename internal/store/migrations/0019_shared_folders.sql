-- Folders a person shared with agents, with "fipni share": each agent named here
-- may edit any page in the folder and its subfolders without waiting for
-- approval. Only a person's command writes here; no agent route does.
CREATE TABLE shared_folders (
	folder TEXT NOT NULL,      -- the folder's path, without a closing "/"
	agent  TEXT NOT NULL,
	since  INTEGER NOT NULL,   -- when, in nanoseconds
	PRIMARY KEY (folder, agent)
);
