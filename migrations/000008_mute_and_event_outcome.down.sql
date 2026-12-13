DELETE FROM event_runs WHERE cancelled;
ALTER TABLE event_runs DROP COLUMN cancelled;
ALTER TABLE chat_profiles DROP COLUMN muted_until;
