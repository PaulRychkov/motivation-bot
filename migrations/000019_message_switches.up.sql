ALTER TABLE chat_profiles ADD COLUMN messages_off jsonb NOT NULL DEFAULT '[]';
ALTER TABLE interventions ADD COLUMN topic text NOT NULL DEFAULT '';
