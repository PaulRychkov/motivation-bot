ALTER TABLE chat_profiles ADD COLUMN phone_limit_min integer CHECK (phone_limit_min IS NULL OR (phone_limit_min >= 1 AND phone_limit_min <= 1440));
