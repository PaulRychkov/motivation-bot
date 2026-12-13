DELETE FROM event_runs WHERE cancelled = 1;
ALTER TABLE event_runs DROP COLUMN cancelled;
ALTER TABLE chat_profiles DROP COLUMN muted_until;
