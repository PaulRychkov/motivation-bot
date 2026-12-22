ALTER TABLE chat_profiles
    ADD COLUMN phone_limit_min integer,
    ADD CONSTRAINT chat_profiles_phone_limit_range CHECK (phone_limit_min IS NULL OR (phone_limit_min >= 1 AND phone_limit_min <= 1440));
