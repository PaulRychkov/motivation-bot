ALTER TABLE chat_profiles ADD COLUMN muted_until timestamptz;
ALTER TABLE event_runs ADD COLUMN cancelled boolean NOT NULL DEFAULT false;
