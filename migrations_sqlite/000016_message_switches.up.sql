ALTER TABLE chat_profiles ADD COLUMN messages_off text NOT NULL DEFAULT '[]';
ALTER TABLE interventions ADD COLUMN topic text NOT NULL DEFAULT '';
