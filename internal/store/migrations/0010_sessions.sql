-- M7: when each agent last started a session (start_session), so the next
-- start can say what changed since. 0 means never.
ALTER TABLE agents ADD COLUMN last_session INTEGER NOT NULL DEFAULT 0;
